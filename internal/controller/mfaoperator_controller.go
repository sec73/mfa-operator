// Copyright (C) 2026 Marco Moenig <marco.moenig@sec73.io>
// SPDX-License-Identifier: AGPL-3.0-only
// Commercial license available at https://sec73.io

package controller

import (
	"context"
	"fmt"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	mfaoperatorv1alpha1 "github.com/sec73/mfa-operator/api/v1alpha1"
)

const (
	mfaOperatorFinalizer = "mfaoperator.sec73.io/finalizer"
	phaseRunning         = "Running"
	phasePending         = "Pending"
	phaseUpdating        = "Updating"
	phaseDegraded        = "Degraded"
	phaseFailed          = "Failed"
	conditionTypeReady   = "Ready"
	requeueAfter         = 10 * time.Second
	requeueAfterFailed   = 30 * time.Second
)

// MFAOperatorReconciler reconciles a MFAOperator object
type MFAOperatorReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=mfaoperator.sec73.io,resources=mfaoperators,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=mfaoperator.sec73.io,resources=mfaoperators/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=mfaoperator.sec73.io,resources=mfaoperators/finalizers,verbs=update
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=core,resources=services;persistentvolumeclaims,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=core,resources=secrets;configmaps,verbs=get;list;watch
// +kubebuilder:rbac:groups=core,resources=events,verbs=create;patch
// +kubebuilder:rbac:groups=networking.k8s.io,resources=ingresses,verbs=get;list;watch;create;update;patch;delete

func (r *MFAOperatorReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	pi := &mfaoperatorv1alpha1.MFAOperator{}
	if err := r.Get(ctx, req.NamespacedName, pi); err != nil {
		if errors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// applyDefaults mutates pi.Spec in-place — must happen before anything else
	r.applyDefaults(pi)

	if !pi.DeletionTimestamp.IsZero() {
		return r.handleDeletion(ctx, pi)
	}

	if !controllerutil.ContainsFinalizer(pi, mfaOperatorFinalizer) {
		controllerutil.AddFinalizer(pi, mfaOperatorFinalizer)
		if err := r.Update(ctx, pi); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	if err := r.validateSecret(ctx, pi); err != nil {
		logger.Error(err, "Secret validation failed")
		return r.setStatus(ctx, pi, phaseFailed, err.Error())
	}

	// ── Managed MariaDB ───────────────────────────────────────────────────────
	if r.isManagedMariaDB(pi) {
		ready, err := r.reconcileMariaDB(ctx, pi)
		if err != nil {
			logger.Error(err, "Failed to reconcile MariaDB")
			return r.setStatus(ctx, pi, phaseFailed, "MariaDB error: "+err.Error())
		}
		if !ready {
			logger.Info("Waiting for MariaDB to become ready")
			if statusErr := r.patchMariaDBStatus(ctx, pi, false); statusErr != nil {
				logger.Error(statusErr, "Failed to patch MariaDB not-ready status")
			}
			return ctrl.Result{RequeueAfter: requeueAfter}, nil
		}
		if err := r.patchMariaDBStatus(ctx, pi, true); err != nil {
			return ctrl.Result{}, err
		}
		logger.Info("MariaDB is ready")
	}

	// ── MFAOperator PVC ───────────────────────────────────────────────────────
	if pi.Spec.Storage != nil {
		if err := r.reconcilePVC(ctx, pi, pi.Name+"-data", pi.Spec.Storage); err != nil {
			logger.Error(err, "Failed to reconcile MFAOperator PVC")
			return r.setStatus(ctx, pi, phaseFailed, err.Error())
		}
	}

	// ── MFAOperator Deployment ────────────────────────────────────────────────
	if err := r.reconcileDeployment(ctx, pi); err != nil {
		logger.Error(err, "Failed to reconcile Deployment")
		return r.setStatus(ctx, pi, phaseFailed, err.Error())
	}

	// ── MFAOperator Service ───────────────────────────────────────────────────
	if err := r.reconcileService(ctx, pi); err != nil {
		logger.Error(err, "Failed to reconcile Service")
		return r.setStatus(ctx, pi, phaseFailed, err.Error())
	}

	// ── Ingress ───────────────────────────────────────────────────────────────
	if pi.Spec.Ingress != nil && pi.Spec.Ingress.Enabled {
		if err := r.reconcileIngress(ctx, pi); err != nil {
			logger.Error(err, "Failed to reconcile Ingress")
			return r.setStatus(ctx, pi, phaseFailed, err.Error())
		}
	} else {
		if err := r.deleteIngress(ctx, pi); err != nil && !errors.IsNotFound(err) {
			return ctrl.Result{}, err
		}
	}

	return r.updateStatusFromDeployment(ctx, pi)
}

// ─── applyDefaults ────────────────────────────────────────────────────────────
// All mutations go through the pointer directly — no local variable copies.

func (r *MFAOperatorReconciler) applyDefaults(pi *mfaoperatorv1alpha1.MFAOperator) {
	if pi.Spec.Image == "" {
		pi.Spec.Image = "docker.io/gpappsoft/privacyidea-docker:latest"
	}
	if pi.Spec.Replicas == nil {
		one := int32(1)
		pi.Spec.Replicas = &one
	}
	if pi.Spec.Workers == 0 {
		pi.Spec.Workers = 4
	}
	if pi.Spec.LogLevel == "" {
		pi.Spec.LogLevel = "INFO"
	}
	if pi.Spec.UpdateStrategy == "" {
		pi.Spec.UpdateStrategy = "RollingUpdate"
	}
	if pi.Spec.Service.Type == "" {
		pi.Spec.Service.Type = corev1.ServiceTypeClusterIP
	}
	if pi.Spec.Service.Port == 0 {
		pi.Spec.Service.Port = 80
	}
	if pi.Spec.Admin.Username == "" {
		pi.Spec.Admin.Username = "admin"
	}
	if pi.Spec.Admin.PasswordSecretKey == "" {
		pi.Spec.Admin.PasswordSecretKey = "PI_ADMIN_PASS"
	}

	// ── MariaDB defaults — write directly through the pointer, never copy ──
	if pi.Spec.Database != nil && pi.Spec.Database.MariaDB != nil {
		m := pi.Spec.Database.MariaDB // m is a *MariaDBConfig — mutations affect the original
		if m.Image == "" {
			m.Image = "mariadb:11.3"
		}
		if m.Database == "" {
			m.Database = "mfaoperator"
		}
		if m.User == "" {
			m.User = "mfaoperator"
		}
		if m.PasswordSecretKey == "" {
			m.PasswordSecretKey = "DB_PASSWORD"
		}
		if m.RootPasswordSecretKey == "" {
			m.RootPasswordSecretKey = "MARIADB_ROOT_PASSWORD"
		}
		if m.Port == 0 {
			m.Port = 3306
		}
		if m.Storage.Size == "" {
			m.Storage.Size = "5Gi"
		}
		if len(m.Storage.AccessModes) == 0 {
			m.Storage.AccessModes = []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}
		}
	}

	// ── External DB defaults ──────────────────────────────────────────────────
	if pi.Spec.Database != nil && pi.Spec.Database.External != nil {
		e := pi.Spec.Database.External // *ExternalDBConfig — mutations affect the original
		if e.Type == "" {
			e.Type = "sqlite"
		}
		if e.Port == 0 {
			e.Port = 3306
		}
		if e.Name == "" {
			e.Name = "mfaoperator"
		}
		if e.User == "" {
			e.User = "mfaoperator"
		}
		if e.PasswordSecretKey == "" {
			e.PasswordSecretKey = "DB_PASSWORD"
		}
	}

	// ── MFAOperator storage defaults ─────────────────────────────────────────
	if pi.Spec.Storage != nil {
		if pi.Spec.Storage.Size == "" {
			pi.Spec.Storage.Size = "1Gi"
		}
		if len(pi.Spec.Storage.AccessModes) == 0 {
			pi.Spec.Storage.AccessModes = []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}
		}
	}
}

// ─── validateSecret ───────────────────────────────────────────────────────────

func (r *MFAOperatorReconciler) validateSecret(ctx context.Context, pi *mfaoperatorv1alpha1.MFAOperator) error {
	secret := &corev1.Secret{}
	if err := r.Get(ctx, types.NamespacedName{Name: pi.Spec.SecretName, Namespace: pi.Namespace}, secret); err != nil {
		return fmt.Errorf("secret %q not found: %w", pi.Spec.SecretName, err)
	}
	required := []string{"PI_PEPPER", "PI_SECRET", pi.Spec.Admin.PasswordSecretKey}
	if r.isManagedMariaDB(pi) {
		m := pi.Spec.Database.MariaDB
		required = append(required, m.RootPasswordSecretKey, m.PasswordSecretKey)
	} else if pi.Spec.Database != nil && pi.Spec.Database.External != nil {
		e := pi.Spec.Database.External
		if e.Type != "sqlite" && e.Type != "" && e.Host != "" {
			required = append(required, e.PasswordSecretKey)
		}
	}
	for _, key := range required {
		if _, ok := secret.Data[key]; !ok {
			return fmt.Errorf("secret %q missing required key %q", pi.Spec.SecretName, key)
		}
	}
	return nil
}

// ─── handleDeletion ───────────────────────────────────────────────────────────

func (r *MFAOperatorReconciler) handleDeletion(ctx context.Context, pi *mfaoperatorv1alpha1.MFAOperator) (ctrl.Result, error) {
	if controllerutil.ContainsFinalizer(pi, mfaOperatorFinalizer) {
		controllerutil.RemoveFinalizer(pi, mfaOperatorFinalizer)
		if err := r.Update(ctx, pi); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

// ─── SetupWithManager ─────────────────────────────────────────────────────────

func (r *MFAOperatorReconciler) SetupWithManager(mgr ctrl.Manager) error {
	// mapToPI returns reconcile requests for any MFAOperator instances in the
	// same namespace that reference the changed Secret or ConfigMap.
	mapToPI := func(ctx context.Context, obj client.Object) []reconcile.Request {
		piList := &mfaoperatorv1alpha1.MFAOperatorList{}
		if err := r.List(ctx, piList, client.InNamespace(obj.GetNamespace())); err != nil {
			return nil
		}
		var reqs []reconcile.Request
		for _, pi := range piList.Items {
			matched := false
			for _, cert := range pi.Spec.LDAPCertificates {
				if cert.SecretName == obj.GetName() || cert.ConfigMapName == obj.GetName() {
					matched = true
					break
				}
			}
			if !matched {
				for _, f := range pi.Spec.CustomFiles {
					if f.SecretName == obj.GetName() || f.ConfigMapName == obj.GetName() {
						matched = true
						break
					}
				}
			}
			if matched {
				reqs = append(reqs, reconcile.Request{
					NamespacedName: types.NamespacedName{Name: pi.Name, Namespace: pi.Namespace},
				})
			}
		}
		return reqs
	}

	return ctrl.NewControllerManagedBy(mgr).
		For(&mfaoperatorv1alpha1.MFAOperator{}).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.Service{}).
		Owns(&corev1.PersistentVolumeClaim{}).
		Owns(&networkingv1.Ingress{}).
		Watches(&corev1.Secret{}, handler.EnqueueRequestsFromMapFunc(mapToPI)).
		Watches(&corev1.ConfigMap{}, handler.EnqueueRequestsFromMapFunc(mapToPI)).
		Complete(r)
}
