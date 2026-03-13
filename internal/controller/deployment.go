// Copyright (C) 2026 Marco Moenig <marco.moenig@sec73.io>
// SPDX-License-Identifier: AGPL-3.0-only
// Commercial license available at https://sec73.io

package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	mfaoperatorv1alpha1 "github.com/sec73/mfa-operator/api/v1alpha1"
)

func (r *MFAOperatorReconciler) reconcileDeployment(ctx context.Context, pi *mfaoperatorv1alpha1.MFAOperator) error {
	contentHash, err := r.mountedContentHash(ctx, pi)
	if err != nil {
		return fmt.Errorf("mounted content hash: %w", err)
	}
	desired := r.buildDeployment(pi, contentHash)
	if err := controllerutil.SetControllerReference(pi, desired, r.Scheme); err != nil {
		return err
	}
	existing := &appsv1.Deployment{}
	err = r.Get(ctx, types.NamespacedName{Name: desired.Name, Namespace: desired.Namespace}, existing)
	if errors.IsNotFound(err) {
		return r.Create(ctx, desired)
	}
	if err != nil {
		return err
	}
	if r.deploymentNeedsUpdate(existing, desired) {
		existing.Spec = desired.Spec
		existing.Labels = desired.Labels
		return r.Update(ctx, existing)
	}
	return nil
}

func (r *MFAOperatorReconciler) deploymentNeedsUpdate(existing, desired *appsv1.Deployment) bool {
	if existing.Spec.Replicas == nil || *existing.Spec.Replicas != *desired.Spec.Replicas {
		return true
	}
	if len(existing.Spec.Template.Spec.Containers) == 0 {
		return true
	}
	ec := existing.Spec.Template.Spec.Containers[0]
	dc := desired.Spec.Template.Spec.Containers[0]
	return ec.Image != dc.Image ||
		!reflect.DeepEqual(ec.Env, dc.Env) ||
		!reflect.DeepEqual(ec.Resources, dc.Resources) ||
		existing.Spec.Template.Annotations["mfaoperator.sec73.io/config-hash"] !=
			desired.Spec.Template.Annotations["mfaoperator.sec73.io/config-hash"]
}

func (r *MFAOperatorReconciler) buildDeployment(pi *mfaoperatorv1alpha1.MFAOperator, contentHash string) *appsv1.Deployment {
	labels := labelsForPI(pi)
	env := r.buildEnvVars(pi)
	volumes, volumeMounts := r.buildVolumes(pi)

	strategyType := appsv1.RollingUpdateDeploymentStrategyType
	if pi.Spec.UpdateStrategy == "Recreate" {
		strategyType = appsv1.RecreateDeploymentStrategyType
	}

	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: pi.Name, Namespace: pi.Namespace, Labels: labels},
		Spec: appsv1.DeploymentSpec{
			Replicas: pi.Spec.Replicas,
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			Strategy: appsv1.DeploymentStrategy{Type: strategyType},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: labels,
					Annotations: map[string]string{
						"mfaoperator.sec73.io/config-hash": configHash(pi) + contentHash,
					},
				},
				Spec: corev1.PodSpec{
					NodeSelector:   pi.Spec.NodeSelector,
					Tolerations:    pi.Spec.Tolerations,
					Affinity:       pi.Spec.Affinity,
					InitContainers: r.buildInitContainers(),
					Containers: []corev1.Container{
						{
							Name:            "mfaoperator",
							Image:           pi.Spec.Image,
							ImagePullPolicy: corev1.PullIfNotPresent,
							Ports:           []corev1.ContainerPort{{Name: "http", ContainerPort: 8080, Protocol: corev1.ProtocolTCP}},
							Env:             env,
							Resources:       pi.Spec.Resources,
							VolumeMounts:    volumeMounts,
							LivenessProbe: &corev1.Probe{
								ProbeHandler:        corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/healthz", Port: intstr.FromInt(8080)}},
								InitialDelaySeconds: 30, PeriodSeconds: 20, FailureThreshold: 5,
							},
							ReadinessProbe: &corev1.Probe{
								ProbeHandler:        corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/healthz", Port: intstr.FromInt(8080)}},
								InitialDelaySeconds: 15, PeriodSeconds: 10, FailureThreshold: 3,
							},
						},
					},
					Volumes: volumes,
				},
			},
		},
	}
}

func (r *MFAOperatorReconciler) buildEnvVars(pi *mfaoperatorv1alpha1.MFAOperator) []corev1.EnvVar {
	secretRef := func(key string) *corev1.EnvVarSource {
		return &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: pi.Spec.SecretName},
				Key:                  key,
			},
		}
	}

	// gpappsoft/privacyidea-docker env vars (from project .env files):
	//   PI_ADMIN, PI_ADMIN_PASS — admin credentials
	//   PI_PEPPER              — maps to PI_PEPPER in pi.cfg
	//   PI_SECRET              — maps to SECRET_KEY in pi.cfg
	//   PI_PORT, PI_LOGLEVEL, GUNICORN_WORKERS
	//   DB_API                 — SQLAlchemy driver e.g. "mysql+pymysql"
	//   DB_HOST, DB_PORT, DB_NAME, DB_USER, DB_PASSWORD
	//   DB_EXTRA_PARAMS        — optional e.g. "?charset=utf8"
	// Required env vars from gpappsoft/privacyidea-docker entrypoint.py:
	//   PI_ADDRESS — bind address for gunicorn (required, crashes without it)
	//   PI_PORT    — bind port for gunicorn (required, crashes without it)
	//   PI_ADMIN, PI_ADMIN_PASS, PI_PEPPER, PI_SECRET — always required
	//   PI_LOGLEVEL — log level (DEBUG, INFO, WARNING, ERROR, CRITICAL)
	//   PI_WORKERS  — number of gunicorn workers
	env := []corev1.EnvVar{
		{Name: "PI_ADDRESS", Value: "0.0.0.0"},
		{Name: "PI_PORT", Value: "8080"},
		{Name: "PI_ADMIN", Value: pi.Spec.Admin.Username},
		{Name: "PI_ADMIN_PASS", ValueFrom: secretRef(pi.Spec.Admin.PasswordSecretKey)},
		{Name: "PI_PEPPER", ValueFrom: secretRef("PI_PEPPER")},
		{Name: "PI_SECRET", ValueFrom: secretRef("PI_SECRET")},
		{Name: "PI_LOGLEVEL", Value: pi.Spec.LogLevel},
		{Name: "PI_WORKERS", Value: fmt.Sprintf("%d", pi.Spec.Workers)},
	}

	if pi.Spec.Database != nil {
		var driver, host, dbName, user, passKey string
		var port int32

		if r.isManagedMariaDB(pi) {
			m := pi.Spec.Database.MariaDB
			driver = "mysql+pymysql"
			host = r.mariadbName(pi) // ClusterIP svc, same namespace
			port = m.Port
			dbName = m.Database
			user = m.User
			passKey = m.PasswordSecretKey
		} else if pi.Spec.Database.External != nil {
			e := pi.Spec.Database.External
			switch e.Type {
			case "mysql":
				driver = "mysql+pymysql"
			case "postgresql":
				driver = "postgresql+psycopg2"
			case "mssql":
				driver = "mssql+pyodbc"
			}
			host = e.Host
			port = e.Port
			dbName = e.Name
			user = e.User
			passKey = e.PasswordSecretKey
		}

		if driver != "" && host != "" {
			env = append(env,
				corev1.EnvVar{Name: "DB_API", Value: driver},
				corev1.EnvVar{Name: "DB_HOST", Value: host},
				corev1.EnvVar{Name: "DB_PORT", Value: fmt.Sprintf("%d", port)},
				corev1.EnvVar{Name: "DB_NAME", Value: dbName},
				corev1.EnvVar{Name: "DB_USER", Value: user},
				corev1.EnvVar{Name: "DB_PASSWORD", ValueFrom: secretRef(passKey)},
			)
		}
	}

	env = append(env, pi.Spec.ExtraEnv...)
	return env
}

// mountedContentHash fetches the actual data from every Secret or ConfigMap
// referenced by ldapCertificates and customFiles, and returns a short hash of
// the combined content. Including this in the pod template annotation ensures
// a rollout happens whenever any mounted file content changes.
func (r *MFAOperatorReconciler) mountedContentHash(ctx context.Context, pi *mfaoperatorv1alpha1.MFAOperator) (string, error) {
	if len(pi.Spec.LDAPCertificates) == 0 && len(pi.Spec.CustomFiles) == 0 {
		return "", nil
	}
	var b strings.Builder
	for _, cert := range pi.Spec.LDAPCertificates {
		if cert.SecretName != "" {
			secret := &corev1.Secret{}
			if err := r.Get(ctx, types.NamespacedName{Name: cert.SecretName, Namespace: pi.Namespace}, secret); err != nil {
				return "", fmt.Errorf("secret %q: %w", cert.SecretName, err)
			}
			b.Write(secret.Data[cert.Key])
		} else if cert.ConfigMapName != "" {
			cm := &corev1.ConfigMap{}
			if err := r.Get(ctx, types.NamespacedName{Name: cert.ConfigMapName, Namespace: pi.Namespace}, cm); err != nil {
				return "", fmt.Errorf("configmap %q: %w", cert.ConfigMapName, err)
			}
			fmt.Fprint(&b, cm.Data[cert.Key])
		}
	}
	for _, f := range pi.Spec.CustomFiles {
		if f.SecretName != "" {
			secret := &corev1.Secret{}
			if err := r.Get(ctx, types.NamespacedName{Name: f.SecretName, Namespace: pi.Namespace}, secret); err != nil {
				return "", fmt.Errorf("secret %q: %w", f.SecretName, err)
			}
			b.Write(secret.Data[f.Key])
		} else if f.ConfigMapName != "" {
			cm := &corev1.ConfigMap{}
			if err := r.Get(ctx, types.NamespacedName{Name: f.ConfigMapName, Namespace: pi.Namespace}, cm); err != nil {
				return "", fmt.Errorf("configmap %q: %w", f.ConfigMapName, err)
			}
			fmt.Fprint(&b, cm.Data[f.Key])
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:8]), nil
}

func (r *MFAOperatorReconciler) buildVolumes(pi *mfaoperatorv1alpha1.MFAOperator) ([]corev1.Volume, []corev1.VolumeMount) {
	dataMount := corev1.VolumeMount{
		Name:      "pidata",
		MountPath: "/privacyidea/etc/persistent",
	}
	var volumes []corev1.Volume
	if pi.Spec.Storage == nil {
		volumes = []corev1.Volume{
			{Name: "pidata", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
		}
	} else {
		volumes = []corev1.Volume{
			{Name: "pidata", VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: pi.Name + "-data"},
			}},
		}
	}
	mounts := []corev1.VolumeMount{dataMount}

	for i, cert := range pi.Spec.LDAPCertificates {
		volName := fmt.Sprintf("ldap-cert-%d", i)
		var volSource corev1.VolumeSource
		if cert.SecretName != "" {
			volSource = corev1.VolumeSource{
				Secret: &corev1.SecretVolumeSource{
					SecretName: cert.SecretName,
					Items:      []corev1.KeyToPath{{Key: cert.Key, Path: cert.FileName}},
				},
			}
		} else if cert.ConfigMapName != "" {
			volSource = corev1.VolumeSource{
				ConfigMap: &corev1.ConfigMapVolumeSource{
					LocalObjectReference: corev1.LocalObjectReference{Name: cert.ConfigMapName},
					Items:                []corev1.KeyToPath{{Key: cert.Key, Path: cert.FileName}},
				},
			}
		}
		volumes = append(volumes, corev1.Volume{Name: volName, VolumeSource: volSource})
		mounts = append(mounts, corev1.VolumeMount{
			Name:      volName,
			MountPath: "/etc/privacyidea/" + cert.FileName,
			SubPath:   cert.FileName,
			ReadOnly:  true,
		})
	}

	for i, f := range pi.Spec.CustomFiles {
		volName := fmt.Sprintf("custom-file-%d", i)
		subPath := f.MountPath[strings.LastIndex(f.MountPath, "/")+1:]
		var volSource corev1.VolumeSource
		if f.SecretName != "" {
			volSource = corev1.VolumeSource{
				Secret: &corev1.SecretVolumeSource{
					SecretName: f.SecretName,
					Items:      []corev1.KeyToPath{{Key: f.Key, Path: subPath}},
				},
			}
		} else if f.ConfigMapName != "" {
			volSource = corev1.VolumeSource{
				ConfigMap: &corev1.ConfigMapVolumeSource{
					LocalObjectReference: corev1.LocalObjectReference{Name: f.ConfigMapName},
					Items:                []corev1.KeyToPath{{Key: f.Key, Path: subPath}},
				},
			}
		}
		volumes = append(volumes, corev1.Volume{Name: volName, VolumeSource: volSource})
		mounts = append(mounts, corev1.VolumeMount{
			Name:      volName,
			MountPath: f.MountPath,
			SubPath:   subPath,
			ReadOnly:  true,
		})
	}

	return volumes, mounts
}

// buildInitContainers returns an initContainer that fixes ownership of the
// persistent volume so the MFAOperator process (non-root) can write to it.
func (r *MFAOperatorReconciler) buildInitContainers() []corev1.Container {
	return []corev1.Container{
		{
			Name:  "fix-permissions",
			Image: "busybox:1.36",
			// MFAOperator image runs as uid 1000 inside the container
			Command: []string{"sh", "-c", "chown -R 1000:1000 /privacyidea/etc/persistent && chmod 750 /privacyidea/etc/persistent"},
			VolumeMounts: []corev1.VolumeMount{
				{Name: "pidata", MountPath: "/privacyidea/etc/persistent"},
			},
			SecurityContext: &corev1.SecurityContext{
				RunAsUser: func() *int64 { v := int64(0); return &v }(), // run as root to chown
			},
		},
	}
}
