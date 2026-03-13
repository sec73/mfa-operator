// Copyright (C) 2026 Marco Moenig <marco.moenig@sec73.io>
// SPDX-License-Identifier: AGPL-3.0-only
// Commercial license available at https://sec73.io

package controller

import (
	"context"
	"reflect"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	mfaoperatorv1alpha1 "github.com/sec73/mfa-operator/api/v1alpha1"
)

func (r *MFAOperatorReconciler) reconcileService(ctx context.Context, pi *mfaoperatorv1alpha1.MFAOperator) error {
	desired := r.buildService(pi)
	if err := controllerutil.SetControllerReference(pi, desired, r.Scheme); err != nil {
		return err
	}
	existing := &corev1.Service{}
	err := r.Get(ctx, types.NamespacedName{Name: desired.Name, Namespace: desired.Namespace}, existing)
	if errors.IsNotFound(err) {
		return r.Create(ctx, desired)
	}
	if err != nil {
		return err
	}
	desired.Spec.ClusterIP = existing.Spec.ClusterIP
	for i := range desired.Spec.Ports {
		for _, ep := range existing.Spec.Ports {
			if ep.Name == desired.Spec.Ports[i].Name && desired.Spec.Ports[i].NodePort == 0 {
				desired.Spec.Ports[i].NodePort = ep.NodePort
			}
		}
	}
	if !serviceNeedsUpdate(existing, desired) {
		return nil
	}
	existing.Spec = desired.Spec
	existing.Labels = desired.Labels
	existing.Annotations = desired.Annotations
	return r.Update(ctx, existing)
}

func serviceNeedsUpdate(existing, desired *corev1.Service) bool {
	return !reflect.DeepEqual(existing.Spec.Ports, desired.Spec.Ports) ||
		existing.Spec.Type != desired.Spec.Type ||
		!reflect.DeepEqual(existing.Labels, desired.Labels) ||
		!reflect.DeepEqual(existing.Annotations, desired.Annotations)
}

func (r *MFAOperatorReconciler) buildService(pi *mfaoperatorv1alpha1.MFAOperator) *corev1.Service {
	labels := labelsForPI(pi)
	// Container always listens on 8080 — targetPort is fixed
	svcPort := corev1.ServicePort{
		Name:       "http",
		Port:       pi.Spec.Service.Port,
		TargetPort: intstr.FromInt(8080),
		Protocol:   corev1.ProtocolTCP,
	}
	if pi.Spec.Service.Type == corev1.ServiceTypeNodePort && pi.Spec.Service.NodePort != 0 {
		svcPort.NodePort = pi.Spec.Service.NodePort
	}
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:        pi.Name,
			Namespace:   pi.Namespace,
			Labels:      labels,
			Annotations: pi.Spec.Service.Annotations,
		},
		Spec: corev1.ServiceSpec{
			Selector: labels,
			Type:     pi.Spec.Service.Type,
			Ports:    []corev1.ServicePort{svcPort},
		},
	}
}
