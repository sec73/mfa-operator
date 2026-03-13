// Copyright (C) 2026 Marco Moenig <marco.moenig@sec73.io>
// SPDX-License-Identifier: AGPL-3.0-only
// Commercial license available at https://sec73.io

package controller

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	mfaoperatorv1alpha1 "github.com/sec73/mfa-operator/api/v1alpha1"
)

func (r *MFAOperatorReconciler) reconcilePVC(ctx context.Context, pi *mfaoperatorv1alpha1.MFAOperator, name string, storage *mfaoperatorv1alpha1.StorageConfig) error {
	storageQty, err := resource.ParseQuantity(storage.Size)
	if err != nil {
		return fmt.Errorf("invalid storage size %q: %w", storage.Size, err)
	}

	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: pi.Namespace,
			Labels:    labelsForPI(pi),
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: storage.AccessModes,
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{
					corev1.ResourceStorage: storageQty,
				},
			},
		},
	}
	if storage.StorageClassName != nil {
		pvc.Spec.StorageClassName = storage.StorageClassName
	}
	if err := controllerutil.SetControllerReference(pi, pvc, r.Scheme); err != nil {
		return err
	}
	existing := &corev1.PersistentVolumeClaim{}
	err = r.Get(ctx, types.NamespacedName{Name: name, Namespace: pi.Namespace}, existing)
	if errors.IsNotFound(err) {
		return r.Create(ctx, pvc)
	}
	return err
}
