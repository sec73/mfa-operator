// Copyright (C) 2026 Marco Moenig <marco.moenig@sec73.io>
// SPDX-License-Identifier: AGPL-3.0-only
// Commercial license available at https://sec73.io

package controller

import (
	"context"
	"reflect"

	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	mfaoperatorv1alpha1 "github.com/sec73/mfa-operator/api/v1alpha1"
)

func (r *MFAOperatorReconciler) reconcileIngress(ctx context.Context, pi *mfaoperatorv1alpha1.MFAOperator) error {
	desired := r.buildIngress(pi)
	if err := controllerutil.SetControllerReference(pi, desired, r.Scheme); err != nil {
		return err
	}
	existing := &networkingv1.Ingress{}
	err := r.Get(ctx, types.NamespacedName{Name: desired.Name, Namespace: desired.Namespace}, existing)
	if errors.IsNotFound(err) {
		return r.Create(ctx, desired)
	}
	if err != nil {
		return err
	}
	if !ingressNeedsUpdate(existing, desired) {
		return nil
	}
	existing.Spec = desired.Spec
	existing.Labels = desired.Labels
	existing.Annotations = desired.Annotations
	return r.Update(ctx, existing)
}

func ingressNeedsUpdate(existing, desired *networkingv1.Ingress) bool {
	return !reflect.DeepEqual(existing.Spec, desired.Spec) ||
		!reflect.DeepEqual(existing.Labels, desired.Labels) ||
		!reflect.DeepEqual(existing.Annotations, desired.Annotations)
}

func (r *MFAOperatorReconciler) deleteIngress(ctx context.Context, pi *mfaoperatorv1alpha1.MFAOperator) error {
	ingress := &networkingv1.Ingress{}
	err := r.Get(ctx, types.NamespacedName{Name: pi.Name, Namespace: pi.Namespace}, ingress)
	if errors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return r.Delete(ctx, ingress)
}

func (r *MFAOperatorReconciler) buildIngress(pi *mfaoperatorv1alpha1.MFAOperator) *networkingv1.Ingress {
	pathType := networkingv1.PathTypePrefix
	ing := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:        pi.Name,
			Namespace:   pi.Namespace,
			Labels:      labelsForPI(pi),
			Annotations: pi.Spec.Ingress.Annotations,
		},
		Spec: networkingv1.IngressSpec{
			IngressClassName: pi.Spec.Ingress.ClassName,
			Rules: []networkingv1.IngressRule{{
				Host: pi.Spec.Ingress.Hostname,
				IngressRuleValue: networkingv1.IngressRuleValue{
					HTTP: &networkingv1.HTTPIngressRuleValue{
						Paths: []networkingv1.HTTPIngressPath{{
							Path:     "/",
							PathType: &pathType,
							Backend: networkingv1.IngressBackend{
								Service: &networkingv1.IngressServiceBackend{
									Name: pi.Name,
									Port: networkingv1.ServiceBackendPort{Number: pi.Spec.Service.Port},
								},
							},
						}},
					},
				},
			}},
		},
	}
	for _, tls := range pi.Spec.Ingress.TLS {
		ing.Spec.TLS = append(ing.Spec.TLS, networkingv1.IngressTLS{Hosts: tls.Hosts, SecretName: tls.SecretName})
	}
	return ing
}
