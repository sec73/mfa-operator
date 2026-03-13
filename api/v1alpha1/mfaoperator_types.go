// Copyright (C) 2026 Marco Moenig <marco.moenig@sec73.io>
// SPDX-License-Identifier: AGPL-3.0-only
// Commercial license available at https://sec73.io

// Package v1alpha1 contains API Schema definitions for the mfaoperator v1alpha1 API group
// +kubebuilder:object:generate=true
// +groupName=mfaoperator.sec73.io
package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// MFAOperatorSpec defines the desired state of MFAOperator
type MFAOperatorSpec struct {
	// Image is the container image for MFAOperator (gpappsoft/privacyidea-docker)
	// +kubebuilder:default="docker.io/gpappsoft/privacyidea-docker:latest"
	Image string `json:"image,omitempty"`

	// Replicas is the number of desired pods
	// +kubebuilder:default=1
	// +kubebuilder:validation:Minimum=0
	Replicas *int32 `json:"replicas,omitempty"`

	// Admin configuration
	// +kubebuilder:validation:Required
	Admin AdminConfig `json:"admin"`

	// Database configuration.
	// If MariaDB.Enabled is true, the operator deploys and manages MariaDB automatically.
	// If MariaDB.Enabled is false (default), set ExternalDB to point at an existing DB.
	Database *DatabaseSpec `json:"database,omitempty"`

	// Service configuration for the MFAOperator application
	Service ServiceConfig `json:"service,omitempty"`

	// Ingress configuration (optional)
	Ingress *IngressConfig `json:"ingress,omitempty"`

	// Storage configuration for MFAOperator persistent data
	Storage *StorageConfig `json:"storage,omitempty"`

	// Extra environment variables to pass to the MFAOperator container
	ExtraEnv []corev1.EnvVar `json:"extraEnv,omitempty"`

	// Resources defines resource requirements for the MFAOperator container
	Resources corev1.ResourceRequirements `json:"resources,omitempty"`

	// UpdateStrategy defines how updates should be applied
	// +kubebuilder:default=RollingUpdate
	// +kubebuilder:validation:Enum=RollingUpdate;Recreate
	UpdateStrategy string `json:"updateStrategy,omitempty"`

	// LogLevel sets the logging verbosity
	// +kubebuilder:default="INFO"
	// +kubebuilder:validation:Enum=DEBUG;INFO;WARNING;ERROR;CRITICAL
	LogLevel string `json:"logLevel,omitempty"`

	// Workers sets the number of Gunicorn workers
	// +kubebuilder:default=4
	// +kubebuilder:validation:Minimum=1
	Workers int32 `json:"workers,omitempty"`

	// Port for the MFAOperator application container
	// +kubebuilder:default=8080
	Port int32 `json:"port,omitempty"`

	// SecretName is the name of an existing secret containing sensitive values.
	// Required keys: PI_PEPPER, PI_SECRET, and the admin password key.
	// If using managed MariaDB: also MARIADB_ROOT_PASSWORD and DB_PASSWORD.
	// +kubebuilder:validation:Required
	SecretName string `json:"secretName"`

	// NodeSelector for pod scheduling
	NodeSelector map[string]string `json:"nodeSelector,omitempty"`

	// Tolerations for pod scheduling
	Tolerations []corev1.Toleration `json:"tolerations,omitempty"`

	// Affinity for pod scheduling
	Affinity *corev1.Affinity `json:"affinity,omitempty"`

	// LDAPCertificates mounts SSL CA certificates into the container for use by LDAP resolvers.
	// Each entry creates a file at /etc/privacyidea/<fileName> inside the MFAOperator container.
	// In the MFAOperator LDAP resolver configuration, set the CA file path to /etc/privacyidea/<fileName>.
	LDAPCertificates []LDAPCertificateMount `json:"ldapCertificates,omitempty"`

	// CustomFiles mounts arbitrary files from Secrets or ConfigMaps into the MFAOperator container.
	// Use this to inject customized static assets such as a logo, menu.html, or baseline.html
	// without requiring an nginx/Apache sidecar.
	// Page title and logo filename can be set via extraEnv (PI_PAGE_TITLE, PI_LOGO).
	CustomFiles []CustomFileMount `json:"customFiles,omitempty"`
}

// CustomFileMount mounts a single file from a Secret or ConfigMap into the MFAOperator container
// at an arbitrary path. Use this to inject customized static assets (logo, menu.html, baseline.html, etc.)
// without requiring an nginx/Apache sidecar. Specify either secretName or configMapName, not both.
type CustomFileMount struct {
	// SecretName is the name of a Secret whose key holds the file content.
	// Mutually exclusive with ConfigMapName.
	SecretName string `json:"secretName,omitempty"`

	// ConfigMapName is the name of a ConfigMap whose key holds the file content.
	// Mutually exclusive with SecretName.
	ConfigMapName string `json:"configMapName,omitempty"`

	// Key is the key within the Secret or ConfigMap that contains the file data.
	// +kubebuilder:validation:Required
	Key string `json:"key"`

	// MountPath is the absolute path (including filename) where the file should appear inside the container.
	// +kubebuilder:validation:Required
	MountPath string `json:"mountPath"`
}

// LDAPCertificateMount defines an SSL CA certificate to mount into the MFAOperator container
// for use by LDAP resolvers. The certificate is exposed as a file at /etc/privacyidea/<fileName>.
// Specify either secretName or configMapName, not both.
type LDAPCertificateMount struct {
	// SecretName is the name of a Secret whose key holds the PEM-encoded CA certificate.
	// Mutually exclusive with ConfigMapName.
	SecretName string `json:"secretName,omitempty"`

	// ConfigMapName is the name of a ConfigMap whose key holds the PEM-encoded CA certificate.
	// Mutually exclusive with SecretName.
	ConfigMapName string `json:"configMapName,omitempty"`

	// Key is the key within the Secret or ConfigMap that contains the certificate data.
	// +kubebuilder:validation:Required
	Key string `json:"key"`

	// FileName is the filename to use inside /etc/privacyidea/ in the container.
	// Reference this as /etc/privacyidea/<fileName> in the LDAP resolver CA file setting.
	// +kubebuilder:validation:Required
	FileName string `json:"fileName"`
}

// AdminConfig holds admin user configuration
type AdminConfig struct {
	// Username for the admin account
	// +kubebuilder:default="admin"
	Username string `json:"username,omitempty"`

	// PasswordSecretKey is the key within SecretName for the admin password
	// +kubebuilder:default="PI_ADMIN_PASS"
	PasswordSecretKey string `json:"passwordSecretKey,omitempty"`
}

// DatabaseSpec is the top-level database configuration.
// Set mariadb.enabled=true to have the operator manage MariaDB,
// or set external to connect to an existing database.
type DatabaseSpec struct {
	// MariaDB configures an operator-managed MariaDB instance
	MariaDB *MariaDBConfig `json:"mariadb,omitempty"`

	// External configures connection to an existing external database
	External *ExternalDBConfig `json:"external,omitempty"`
}

// MariaDBConfig configures the operator-managed MariaDB deployment
type MariaDBConfig struct {
	// Enabled controls whether the operator deploys and manages MariaDB
	// +kubebuilder:default=false
	Enabled bool `json:"enabled"`

	// Image for MariaDB
	// +kubebuilder:default="mariadb:11.3"
	Image string `json:"image,omitempty"`

	// Database name to create
	// +kubebuilder:default="mfaoperator"
	Database string `json:"database,omitempty"`

	// User to create for MFAOperator
	// +kubebuilder:default="mfaoperator"
	User string `json:"user,omitempty"`

	// PasswordSecretKey is the key in SecretName for the MFAOperator DB user password
	// +kubebuilder:default="DB_PASSWORD"
	PasswordSecretKey string `json:"passwordSecretKey,omitempty"`

	// RootPasswordSecretKey is the key in SecretName for the MariaDB root password
	// +kubebuilder:default="MARIADB_ROOT_PASSWORD"
	RootPasswordSecretKey string `json:"rootPasswordSecretKey,omitempty"`

	// Storage for MariaDB data
	Storage StorageConfig `json:"storage,omitempty"`

	// Resources for the MariaDB container
	Resources corev1.ResourceRequirements `json:"resources,omitempty"`

	// Port for MariaDB
	// +kubebuilder:default=3306
	Port int32 `json:"port,omitempty"`
}

// ExternalDBConfig connects MFAOperator to an existing external database
type ExternalDBConfig struct {
	// Type of database: mysql, postgresql, or sqlite
	// +kubebuilder:validation:Enum=mysql;postgresql;sqlite
	// +kubebuilder:default=sqlite
	Type string `json:"type,omitempty"`

	// Host of the database server
	Host string `json:"host,omitempty"`

	// Port of the database server
	// +kubebuilder:default=3306
	Port int32 `json:"port,omitempty"`

	// Name of the database
	// +kubebuilder:default="mfaoperator"
	Name string `json:"name,omitempty"`

	// User for database authentication
	// +kubebuilder:default="mfaoperator"
	User string `json:"user,omitempty"`

	// PasswordSecretKey is the key within SecretName for the database password
	// +kubebuilder:default="DB_PASSWORD"
	PasswordSecretKey string `json:"passwordSecretKey,omitempty"`
}

// ServiceConfig defines the Kubernetes service for MFAOperator
type ServiceConfig struct {
	// Type of service
	// +kubebuilder:default=ClusterIP
	// +kubebuilder:validation:Enum=ClusterIP;NodePort;LoadBalancer
	Type corev1.ServiceType `json:"type,omitempty"`

	// Port exposed by the service
	// +kubebuilder:default=80
	Port int32 `json:"port,omitempty"`

	// NodePort (only valid when Type=NodePort)
	// +optional
	NodePort int32 `json:"nodePort,omitempty"`

	// Annotations for the service
	Annotations map[string]string `json:"annotations,omitempty"`
}

// IngressConfig defines an optional Kubernetes Ingress
type IngressConfig struct {
	// Enabled controls whether an Ingress is created
	Enabled bool `json:"enabled,omitempty"`

	// ClassName is the IngressClass
	ClassName *string `json:"className,omitempty"`

	// Hostname for the ingress rule
	Hostname string `json:"hostname"`

	// Annotations for the Ingress
	Annotations map[string]string `json:"annotations,omitempty"`

	// TLS configuration
	TLS []IngressTLS `json:"tls,omitempty"`
}

// IngressTLS defines TLS settings for Ingress
type IngressTLS struct {
	// SecretName for the TLS certificate
	SecretName string `json:"secretName"`

	// Hosts covered by the TLS certificate
	Hosts []string `json:"hosts,omitempty"`
}

// StorageConfig defines persistent storage options
type StorageConfig struct {
	// StorageClassName for the PVC
	StorageClassName *string `json:"storageClassName,omitempty"`

	// Size of the persistent volume
	// +kubebuilder:default="1Gi"
	Size string `json:"size,omitempty"`

	// AccessModes for the PVC
	// +kubebuilder:default={"ReadWriteOnce"}
	AccessModes []corev1.PersistentVolumeAccessMode `json:"accessModes,omitempty"`
}

// MFAOperatorStatus defines the observed state of MFAOperator
type MFAOperatorStatus struct {
	// Conditions represent the latest available observations
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// ReadyReplicas is the number of ready MFAOperator pods
	ReadyReplicas int32 `json:"readyReplicas,omitempty"`

	// Phase is the current lifecycle phase
	// +kubebuilder:validation:Enum=Pending;Running;Updating;Degraded;Failed
	Phase string `json:"phase,omitempty"`

	// ObservedGeneration is the most recently observed generation
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// CurrentImage is the MFAOperator image currently deployed
	CurrentImage string `json:"currentImage,omitempty"`

	// MariaDBReady indicates whether the managed MariaDB is ready
	MariaDBReady bool `json:"mariadbReady,omitempty"`

	// Message provides a human-readable status summary
	Message string `json:"message,omitempty"`
}

// MFAOperator is the Schema for the mfaoperators API
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:subresource:scale:specpath=.spec.replicas,statuspath=.status.readyReplicas
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Ready",type=integer,JSONPath=".status.readyReplicas"
// +kubebuilder:printcolumn:name="MariaDB",type=boolean,JSONPath=".status.mariadbReady"
// +kubebuilder:printcolumn:name="Image",type=string,JSONPath=".status.currentImage"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"
type MFAOperator struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MFAOperatorSpec   `json:"spec,omitempty"`
	Status MFAOperatorStatus `json:"status,omitempty"`
}

// MFAOperatorList contains a list of MFAOperator
// +kubebuilder:object:root=true
type MFAOperatorList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MFAOperator `json:"items"`
}

func init() {
	SchemeBuilder.Register(&MFAOperator{}, &MFAOperatorList{})
}
