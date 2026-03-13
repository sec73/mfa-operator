// Copyright (C) 2026 Marco Moenig <marco.moenig@sec73.io>
// SPDX-License-Identifier: AGPL-3.0-only
// Commercial license available at https://sec73.io

package controller

import (
	"context"
	"fmt"
	"reflect"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	mfaoperatorv1alpha1 "github.com/sec73/mfa-operator/api/v1alpha1"
)

func (r *MFAOperatorReconciler) isManagedMariaDB(pi *mfaoperatorv1alpha1.MFAOperator) bool {
	return pi.Spec.Database != nil &&
		pi.Spec.Database.MariaDB != nil &&
		pi.Spec.Database.MariaDB.Enabled
}

func (r *MFAOperatorReconciler) reconcileMariaDB(ctx context.Context, pi *mfaoperatorv1alpha1.MFAOperator) (bool, error) {
	m := pi.Spec.Database.MariaDB

	// 1. PVC
	if err := r.reconcilePVC(ctx, pi, r.mariadbPVCName(pi), &m.Storage); err != nil {
		return false, fmt.Errorf("mariadb pvc: %w", err)
	}

	// 2. Deployment
	desired := r.buildMariaDBDeployment(pi)
	if err := controllerutil.SetControllerReference(pi, desired, r.Scheme); err != nil {
		return false, err
	}
	existingDep := &appsv1.Deployment{}
	err := r.Get(ctx, types.NamespacedName{Name: desired.Name, Namespace: desired.Namespace}, existingDep)
	if errors.IsNotFound(err) {
		if createErr := r.Create(ctx, desired); createErr != nil {
			return false, createErr
		}
		// Created — re-fetch so we have the real object with Status populated
		if getErr := r.Get(ctx, types.NamespacedName{Name: desired.Name, Namespace: desired.Namespace}, existingDep); getErr != nil {
			return false, nil // can't read yet — requeue
		}
	} else if err != nil {
		return false, err
	} else {
		if r.mariaDBDeploymentNeedsUpdate(existingDep, desired) {
			existingDep.Spec = desired.Spec
			if err := r.Update(ctx, existingDep); err != nil {
				return false, err
			}
		}
	}

	// 3. Service
	svc := r.buildMariaDBService(pi)
	if err := controllerutil.SetControllerReference(pi, svc, r.Scheme); err != nil {
		return false, err
	}
	existingSvc := &corev1.Service{}
	err = r.Get(ctx, types.NamespacedName{Name: svc.Name, Namespace: svc.Namespace}, existingSvc)
	if errors.IsNotFound(err) {
		if createErr := r.Create(ctx, svc); createErr != nil {
			return false, createErr
		}
	} else if err != nil {
		return false, err
	}

	// 4. Readiness — re-fetch to get the current Status (the local object may be stale)
	current := &appsv1.Deployment{}
	if err := r.Get(ctx, types.NamespacedName{Name: desired.Name, Namespace: desired.Namespace}, current); err != nil {
		return false, err
	}
	return current.Status.ReadyReplicas >= 1, nil
}

func (r *MFAOperatorReconciler) mariadbName(pi *mfaoperatorv1alpha1.MFAOperator) string {
	return pi.Name + "-mariadb"
}

func (r *MFAOperatorReconciler) mariadbPVCName(pi *mfaoperatorv1alpha1.MFAOperator) string {
	return pi.Name + "-mariadb-data"
}

func (r *MFAOperatorReconciler) buildMariaDBDeployment(pi *mfaoperatorv1alpha1.MFAOperator) *appsv1.Deployment {
	m := pi.Spec.Database.MariaDB
	name := r.mariadbName(pi)
	labels := labelsForMariaDB(pi)
	one := int32(1)
	recreate := appsv1.RecreateDeploymentStrategyType

	secretRef := func(key string) *corev1.EnvVarSource {
		return &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: pi.Spec.SecretName},
				Key:                  key,
			},
		}
	}

	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: pi.Namespace,
			Labels:    labels,
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &one,
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			Strategy: appsv1.DeploymentStrategy{Type: recreate},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					NodeSelector: pi.Spec.NodeSelector,
					Tolerations:  pi.Spec.Tolerations,
					Containers: []corev1.Container{
						{
							Name:            "mariadb",
							Image:           m.Image,
							ImagePullPolicy: corev1.PullIfNotPresent,
							Ports: []corev1.ContainerPort{
								{Name: "mysql", ContainerPort: m.Port, Protocol: corev1.ProtocolTCP},
							},
							Env: []corev1.EnvVar{
								{Name: "MARIADB_ROOT_PASSWORD", ValueFrom: secretRef(m.RootPasswordSecretKey)},
								{Name: "MARIADB_DATABASE", Value: m.Database},
								{Name: "MARIADB_USER", Value: m.User},
								{Name: "MARIADB_PASSWORD", ValueFrom: secretRef(m.PasswordSecretKey)},
							},
							Resources: m.Resources,
							VolumeMounts: []corev1.VolumeMount{
								{Name: "data", MountPath: "/var/lib/mysql"},
							},
							ReadinessProbe: &corev1.Probe{
								ProbeHandler: corev1.ProbeHandler{
									Exec: &corev1.ExecAction{
										Command: []string{"healthcheck.sh", "--connect", "--innodb_initialized"},
									},
								},
								InitialDelaySeconds: 15,
								PeriodSeconds:       5,
								FailureThreshold:    12,
							},
							LivenessProbe: &corev1.Probe{
								ProbeHandler: corev1.ProbeHandler{
									Exec: &corev1.ExecAction{
										Command: []string{"healthcheck.sh", "--connect"},
									},
								},
								InitialDelaySeconds: 60,
								PeriodSeconds:       20,
								FailureThreshold:    5,
							},
						},
					},
					Volumes: []corev1.Volume{
						{
							Name: "data",
							VolumeSource: corev1.VolumeSource{
								PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: r.mariadbPVCName(pi),
								},
							},
						},
					},
				},
			},
		},
	}
}

func (r *MFAOperatorReconciler) buildMariaDBService(pi *mfaoperatorv1alpha1.MFAOperator) *corev1.Service {
	m := pi.Spec.Database.MariaDB
	name := r.mariadbName(pi)
	labels := labelsForMariaDB(pi)
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: pi.Namespace, Labels: labels},
		Spec: corev1.ServiceSpec{
			Selector: labels,
			Type:     corev1.ServiceTypeClusterIP,
			Ports: []corev1.ServicePort{
				{
					Name:       "mysql",
					Port:       m.Port,
					TargetPort: intstr.FromInt(int(m.Port)),
					Protocol:   corev1.ProtocolTCP,
				},
			},
		},
	}
}

func (r *MFAOperatorReconciler) patchMariaDBStatus(ctx context.Context, pi *mfaoperatorv1alpha1.MFAOperator, ready bool) error {
	if pi.Status.MariaDBReady == ready {
		return nil
	}
	pi.Status.MariaDBReady = ready
	return r.Status().Update(ctx, pi)
}

func (r *MFAOperatorReconciler) mariaDBDeploymentNeedsUpdate(existing, desired *appsv1.Deployment) bool {
	if len(existing.Spec.Template.Spec.Containers) == 0 {
		return true
	}
	ec := existing.Spec.Template.Spec.Containers[0]
	dc := desired.Spec.Template.Spec.Containers[0]
	return ec.Image != dc.Image ||
		!reflect.DeepEqual(ec.Env, dc.Env) ||
		!reflect.DeepEqual(ec.Resources, dc.Resources)
}
