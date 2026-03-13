// Copyright (C) 2026 Marco Moenig <marco.moenig@sec73.io>
// SPDX-License-Identifier: AGPL-3.0-only
// Commercial license available at https://sec73.io

package controller

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"

	mfaoperatorv1alpha1 "github.com/sec73/mfa-operator/api/v1alpha1"
)

func (r *MFAOperatorReconciler) updateStatusFromDeployment(ctx context.Context, pi *mfaoperatorv1alpha1.MFAOperator) (ctrl.Result, error) {
	deployment := &appsv1.Deployment{}
	if err := r.Get(ctx, types.NamespacedName{Name: pi.Name, Namespace: pi.Namespace}, deployment); err != nil {
		return ctrl.Result{}, err
	}

	desired := *pi.Spec.Replicas
	ready := deployment.Status.ReadyReplicas
	updated := deployment.Status.UpdatedReplicas

	phase := phaseRunning
	message := fmt.Sprintf("%d/%d replicas ready", ready, desired)
	switch {
	case ready == 0 && desired > 0:
		phase = phasePending
		message = "Waiting for pods to become ready"
	case updated < desired:
		phase = phaseUpdating
		message = fmt.Sprintf("Rolling update in progress (%d/%d updated)", updated, desired)
	case ready < desired:
		phase = phaseDegraded
		message = fmt.Sprintf("Only %d of %d replicas are ready", ready, desired)
	}

	changed := pi.Status.Phase != phase ||
		pi.Status.ReadyReplicas != ready ||
		pi.Status.CurrentImage != pi.Spec.Image ||
		pi.Status.ObservedGeneration != pi.Generation

	if changed {
		pi.Status.Phase = phase
		pi.Status.ReadyReplicas = ready
		pi.Status.CurrentImage = pi.Spec.Image
		pi.Status.ObservedGeneration = pi.Generation
		pi.Status.Message = message
		setCondition(&pi.Status, metav1.Condition{
			Type:               conditionTypeReady,
			Status:             metav1.ConditionStatus(boolToConditionStatus(ready >= desired && desired > 0)),
			Reason:             phase,
			Message:            message,
			ObservedGeneration: pi.Generation,
		})
		if err := r.Status().Update(ctx, pi); err != nil {
			return ctrl.Result{}, err
		}
	}

	if phase != phaseRunning {
		return ctrl.Result{RequeueAfter: requeueAfter}, nil
	}
	return ctrl.Result{}, nil
}

func (r *MFAOperatorReconciler) setStatus(ctx context.Context, pi *mfaoperatorv1alpha1.MFAOperator, phase, message string) (ctrl.Result, error) {
	pi.Status.Phase = phase
	pi.Status.Message = message
	if err := r.Status().Update(ctx, pi); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: requeueAfterFailed}, nil
}
