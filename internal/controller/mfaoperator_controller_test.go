// Copyright (C) 2026 Marco Moenig <marco.moenig@sec73.io>
// SPDX-License-Identifier: AGPL-3.0-only
// Commercial license available at https://sec73.io

package controller_test

import (
	"context"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	mfaoperatorv1alpha1 "github.com/sec73/mfa-operator/api/v1alpha1"
	"github.com/sec73/mfa-operator/internal/controller"
)

func setupScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(s)
	_ = mfaoperatorv1alpha1.AddToScheme(s)
	return s
}

func makeSecret(name, namespace string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Data: map[string][]byte{
			"PI_ADMIN_PASS": []byte("pass"),
			"PI_PEPPER":     []byte("pepper"),
			"PI_SECRET":     []byte("secret"),
		},
	}
}

func makePI(name, namespace, secretName string) *mfaoperatorv1alpha1.MFAOperator {
	replicas := int32(1)
	return &mfaoperatorv1alpha1.MFAOperator{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: mfaoperatorv1alpha1.MFAOperatorSpec{
			Image:      "docker.io/gpappsoft/privacyidea-docker:latest",
			Replicas:   &replicas,
			SecretName: secretName,
			Admin: mfaoperatorv1alpha1.AdminConfig{
				Username:          "admin",
				PasswordSecretKey: "PI_ADMIN_PASS",
			},
			Port:           8080,
			Workers:        4,
			LogLevel:       "INFO",
			UpdateStrategy: "RollingUpdate",
			Service: mfaoperatorv1alpha1.ServiceConfig{
				Type: corev1.ServiceTypeClusterIP,
				Port: 80,
			},
		},
	}
}

func TestReconcile_CreatesDeployment(t *testing.T) {
	scheme := setupScheme(t)
	pi := makePI("test-pi", "default", "test-secret")
	secret := makeSecret("test-secret", "default")

	c := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(pi, secret).
		WithStatusSubresource(&mfaoperatorv1alpha1.MFAOperator{}).
		Build()

	r := &controller.MFAOperatorReconciler{Client: c, Scheme: scheme}
	ctx := context.Background()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: "test-pi", Namespace: "default"}}

	// First reconcile adds the finalizer and requeues
	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatalf("first Reconcile returned error: %v", err)
	}
	// Second reconcile creates resources
	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatalf("second Reconcile returned error: %v", err)
	}

	// Expect Deployment to be created
	dep := &appsv1.Deployment{}
	if err := c.Get(ctx, types.NamespacedName{Name: "test-pi", Namespace: "default"}, dep); err != nil {
		t.Fatalf("Deployment not created: %v", err)
	}

	if dep.Spec.Template.Spec.Containers[0].Image != "docker.io/gpappsoft/privacyidea-docker:latest" {
		t.Errorf("unexpected image: %s", dep.Spec.Template.Spec.Containers[0].Image)
	}
}

func TestReconcile_CreatesService(t *testing.T) {
	scheme := setupScheme(t)
	pi := makePI("test-pi", "default", "test-secret")
	secret := makeSecret("test-secret", "default")

	c := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(pi, secret).
		WithStatusSubresource(&mfaoperatorv1alpha1.MFAOperator{}).
		Build()

	r := &controller.MFAOperatorReconciler{Client: c, Scheme: scheme}
	ctx := context.Background()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: "test-pi", Namespace: "default"}}

	_, _ = r.Reconcile(ctx, req) // adds finalizer
	_, _ = r.Reconcile(ctx, req) // creates resources

	svc := &corev1.Service{}
	if err := c.Get(ctx, types.NamespacedName{Name: "test-pi", Namespace: "default"}, svc); err != nil {
		t.Fatalf("Service not created: %v", err)
	}
	if svc.Spec.Type != corev1.ServiceTypeClusterIP {
		t.Errorf("expected ClusterIP, got %s", svc.Spec.Type)
	}
}

func TestReconcile_MissingSecret_SetsFailed(t *testing.T) {
	scheme := setupScheme(t)
	pi := makePI("test-pi", "default", "nonexistent-secret")

	c := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(pi).
		WithStatusSubresource(&mfaoperatorv1alpha1.MFAOperator{}).
		Build()

	r := &controller.MFAOperatorReconciler{Client: c, Scheme: scheme}
	ctx := context.Background()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: "test-pi", Namespace: "default"}}

	_, _ = r.Reconcile(ctx, req) // adds finalizer
	_, _ = r.Reconcile(ctx, req) // validates secret → sets Failed status

	updated := &mfaoperatorv1alpha1.MFAOperator{}
	_ = c.Get(ctx, types.NamespacedName{Name: "test-pi", Namespace: "default"}, updated)
	if updated.Status.Phase != "Failed" {
		t.Errorf("expected phase Failed, got %q", updated.Status.Phase)
	}
}

func TestReconcile_CreatesPVC_WhenStorageConfigured(t *testing.T) {
	scheme := setupScheme(t)
	pi := makePI("test-pi", "default", "test-secret")
	pi.Spec.Storage = &mfaoperatorv1alpha1.StorageConfig{
		Size:        "2Gi",
		AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
	}
	secret := makeSecret("test-secret", "default")

	c := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(pi, secret).
		WithStatusSubresource(&mfaoperatorv1alpha1.MFAOperator{}).
		Build()

	r := &controller.MFAOperatorReconciler{Client: c, Scheme: scheme}
	ctx := context.Background()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: "test-pi", Namespace: "default"}}

	_, _ = r.Reconcile(ctx, req) // adds finalizer
	_, _ = r.Reconcile(ctx, req) // creates resources

	pvc := &corev1.PersistentVolumeClaim{}
	if err := c.Get(ctx, types.NamespacedName{Name: "test-pi-data", Namespace: "default"}, pvc); err != nil {
		t.Fatalf("PVC not created: %v", err)
	}
}

// Ensure test file compiles in CI even without a live cluster
var _ = time.Now
