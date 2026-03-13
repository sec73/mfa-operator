// Copyright (C) 2026 Marco Moenig <marco.moenig@sec73.io>
// SPDX-License-Identifier: AGPL-3.0-only
// Commercial license available at https://sec73.io

package controller

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	mfaoperatorv1alpha1 "github.com/sec73/mfa-operator/api/v1alpha1"
)

func labelsForPI(pi *mfaoperatorv1alpha1.MFAOperator) map[string]string {
	return map[string]string{
		"app.kubernetes.io/name":       "mfaoperator",
		"app.kubernetes.io/instance":   pi.Name,
		"app.kubernetes.io/managed-by": "mfa-operator",
	}
}

func labelsForMariaDB(pi *mfaoperatorv1alpha1.MFAOperator) map[string]string {
	return map[string]string{
		"app.kubernetes.io/name":       "mariadb",
		"app.kubernetes.io/instance":   pi.Name + "-mariadb",
		"app.kubernetes.io/managed-by": "mfa-operator",
	}
}

// configHash hashes the spec fields that affect the deployment configuration.
// Changes to these values update the pod template annotation and trigger a rollout.
func configHash(pi *mfaoperatorv1alpha1.MFAOperator) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s|%d|%s|%s", pi.Spec.Image, pi.Spec.SecretName, pi.Spec.Workers, pi.Spec.LogLevel, pi.Spec.Admin.Username)
	if pi.Spec.Database != nil && pi.Spec.Database.MariaDB != nil {
		fmt.Fprintf(&b, "|mariadb|%s", pi.Spec.Database.MariaDB.Image)
	}
	if pi.Spec.Database != nil && pi.Spec.Database.External != nil {
		e := pi.Spec.Database.External
		fmt.Fprintf(&b, "|%s|%s|%d", e.Type, e.Host, e.Port)
	}
	for _, cert := range pi.Spec.LDAPCertificates {
		fmt.Fprintf(&b, "|ldapcert|%s|%s|%s|%s", cert.SecretName, cert.ConfigMapName, cert.Key, cert.FileName)
	}
	for _, f := range pi.Spec.CustomFiles {
		fmt.Fprintf(&b, "|customfile|%s|%s|%s|%s", f.SecretName, f.ConfigMapName, f.Key, f.MountPath)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func setCondition(status *mfaoperatorv1alpha1.MFAOperatorStatus, condition metav1.Condition) {
	condition.LastTransitionTime = metav1.Now()
	for i, c := range status.Conditions {
		if c.Type == condition.Type {
			if c.Status != condition.Status {
				status.Conditions[i] = condition
			}
			return
		}
	}
	status.Conditions = append(status.Conditions, condition)
}

func boolToConditionStatus(b bool) string {
	if b {
		return "True"
	}
	return "False"
}
