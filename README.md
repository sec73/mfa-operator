# MFAOperator Kubernetes Operator

A Kubernetes operator written in Go that manages [privacyidea-docker](https://github.com/gpappsoft/privacyidea-docker) instances as first-class Kubernetes resources. The operator handles the full lifecycle — creation, configuration, updates, and deletion — for any number of independent MFAOperator deployments on a single cluster.

## Features

- **Custom Resource Definition (`MFAOperator`)** — declare instances declaratively in YAML
- **Multi-instance management** — run as many named instances as you need, in any namespace
- **Rolling updates** — image, worker count, or config changes trigger a controlled rolling update
- **Persistent storage** — optional PVC-backed `/privacyidea/etc/persistent` mount
- **Database backends** — SQLite (dev), MySQL/MariaDB, or PostgreSQL
- **Ingress support** — optional Ingress with TLS, any IngressClass
- **Secret references** — sensitive values (`PI_PEPPER`, `PI_SECRET`, admin password, DB password) are always pulled from a Kubernetes Secret — never stored in the CR
- **LDAP CA certificates** — mount per-resolver SSL CA certificates from Secrets or ConfigMaps into the container; the operator triggers an automatic rolling restart whenever certificate content changes
- **UI customization** — inject custom logo, menu, header/footer, and tokenwizard HTML directly from ConfigMaps or Secrets without an nginx/Apache sidecar
- **Status subresource** — real-time `Phase`, `ReadyReplicas`, and `Conditions` reported on each CR
- **Scale subresource** — `kubectl scale mfaoperator my-instance --replicas=3`
- **Leader election** — safe for HA operator deployments
- **Minimal RBAC** — operator only requests the permissions it needs

## License

This project is licensed under the **GNU AGPL v3** for open source use.

If you want to use this software in a proprietary or commercial 
context without AGPL obligations, a commercial license is available.

👉 [Get a commercial license](https://sec73.io)

For questions: license@sec73.io

## Architecture

```
┌─────────────────────────────────────────────────────────┐
│  Kubernetes Cluster                                     │
│                                                         │
│  ┌──────────────────────┐                               │
│  │  mfa-operator │ ← watches MFAOperator CRs   │
│  └─────────┬────────────┘                               │
│            │ reconciles                                 │
│            ▼                                            │
│  ┌─────────────────────────────────────────────┐        │
│  │  MFAOperator CR (e.g. "prod", "staging")   │        │
│  └─────────────────────────────────────────────┘        │
│            │ creates/updates/deletes                    │
│            ▼                                            │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌────────┐  │
│  │Deployment│  │ Service  │  │   PVC    │  │Ingress │  │
│  └──────────┘  └──────────┘  └──────────┘  └────────┘  │
```

## Quick Start

### Prerequisites

- Kubernetes 1.26+
- `kubectl` configured
- Go 1.21+ (to build from source)

### 1. Install the CRD

```bash
kubectl apply -f config/crd/bases/mfaoperator.sec73.io_mfaoperators.yaml
```

### 2. Deploy the operator

```bash
kubectl apply -f config/rbac/role.yaml
kubectl apply -f config/manager/manager.yaml
```

Or use the Makefile:

```bash
make deploy IMAGE_REPO=your-registry/mfa-operator IMAGE_TAG=latest
```

### 3. Create a Secret

The operator **never** stores sensitive values in the CR. Create a Secret first:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: mfaoperator-secrets
  namespace: default
type: Opaque
stringData:
  PI_ADMIN_PASS: "changeme"
  PI_PEPPER: "a-random-32-char-minimum-pepper!!"
  PI_SECRET: "a-random-32-char-minimum-secret!!"
  # DB_PASSWORD: "db-pass"  # only needed for MySQL/PostgreSQL
```

### 4. Deploy a MFAOperator instance

```yaml
apiVersion: mfaoperator.sec73.io/v1alpha1
kind: MFAOperator
metadata:
  name: my-mfaoperator
  namespace: default
spec:
  image: docker.io/gpappsoft/privacyidea-docker:latest
  replicas: 1
  secretName: mfaoperator-secrets
  admin:
    username: admin
  service:
    type: ClusterIP
    port: 80
```

```bash
kubectl apply -f my-mfaoperator.yaml
kubectl get mfaoperator -w
```

## Custom Resource Reference

| Field | Type | Default | Description |
|---|---|---|---|
| `spec.image` | string | `gpappsoft/privacyidea-docker:latest` | Container image |
| `spec.replicas` | int | `1` | Number of pods |
| `spec.secretName` | string | **required** | K8s Secret with `PI_PEPPER`, `PI_SECRET`, admin password |
| `spec.admin.username` | string | `admin` | Admin account name |
| `spec.admin.passwordSecretKey` | string | `PI_ADMIN_PASS` | Key in Secret for admin password |
| `spec.database.type` | string | `sqlite` | `sqlite`, `mysql`, or `postgresql` |
| `spec.database.host` | string | — | Database hostname |
| `spec.database.port` | int | `3306` | Database port |
| `spec.database.name` | string | `mfaoperator` | Database name |
| `spec.database.user` | string | `mfaoperator` | Database user |
| `spec.database.passwordSecretKey` | string | `DB_PASSWORD` | Key in Secret for DB password |
| `spec.storage.size` | string | `1Gi` | PVC size (omit for emptyDir) |
| `spec.storage.storageClassName` | string | — | StorageClass for PVC |
| `spec.service.type` | string | `ClusterIP` | `ClusterIP`, `NodePort`, `LoadBalancer` |
| `spec.service.port` | int | `80` | Service port |
| `spec.ingress.enabled` | bool | `false` | Create an Ingress |
| `spec.ingress.hostname` | string | — | Hostname for Ingress rule |
| `spec.ingress.className` | string | — | IngressClass (e.g. `nginx`) |
| `spec.ingress.tls` | list | — | TLS configuration |
| `spec.logLevel` | string | `INFO` | `DEBUG`, `INFO`, `WARNING`, `ERROR`, `CRITICAL` |
| `spec.workers` | int | `4` | Gunicorn worker count |
| `spec.updateStrategy` | string | `RollingUpdate` | `RollingUpdate` or `Recreate` |
| `spec.resources` | ResourceRequirements | — | CPU/memory requests and limits |
| `spec.extraEnv` | `[]EnvVar` | — | Additional environment variables |
| `spec.nodeSelector` | map | — | Node selector labels |
| `spec.tolerations` | list | — | Pod tolerations |
| `spec.affinity` | Affinity | — | Pod affinity rules |
| `spec.ldapCertificates` | list | — | SSL CA certificates to mount for LDAP resolvers (see below) |
| `spec.customFiles` | list | — | Arbitrary files to inject into the container for UI customization (see below) |

### LDAP CA Certificates

To use TLS with an LDAP resolver, MFAOperator needs a local CA certificate file. The operator mounts certificates from Secrets or ConfigMaps into the container at `/etc/privacyidea/<fileName>`.

**`spec.ldapCertificates[]` fields:**

| Field | Type | Description |
|---|---|---|
| `secretName` | string | Name of a Secret containing the PEM certificate (mutually exclusive with `configMapName`) |
| `configMapName` | string | Name of a ConfigMap containing the PEM certificate (mutually exclusive with `secretName`) |
| `key` | string | Key within the Secret or ConfigMap that holds the certificate data |
| `fileName` | string | Filename to create at `/etc/privacyidea/` inside the container |

**Example:**

```yaml
spec:
  ldapCertificates:
    - secretName: my-ldap-ca
      key: ca.crt
      fileName: ldap-ca.crt
```

In the MFAOperator LDAP resolver settings, set the CA file to `/etc/privacyidea/ldap-ca.crt`. Multiple entries are supported, each producing a separate file.

The operator **watches** each referenced Secret and ConfigMap. When certificate content changes, a reconcile is triggered automatically and the deployment rolls to pick up the new file — no manual restart needed.

### UI Customization

MFAOperator supports several static customizations (logo, page title, menu, header/footer, tokenwizard). The `spec.customFiles` field mounts files from Secrets or ConfigMaps into the container at arbitrary paths — no nginx or Apache sidecar required.

**`spec.customFiles[]` fields:**

| Field | Type | Description |
|---|---|---|
| `secretName` | string | Name of a Secret containing the file (mutually exclusive with `configMapName`) |
| `configMapName` | string | Name of a ConfigMap containing the file (mutually exclusive with `secretName`) |
| `key` | string | Key within the Secret or ConfigMap that holds the file data |
| `mountPath` | string | Absolute path (including filename) where the file appears inside the container |

**Customization reference:**

| What | `pi.cfg` / env var | `mountPath` inside container |
|---|---|---|
| Page title | `PI_PAGE_TITLE` via `spec.extraEnv` | — |
| Logo filename | `PI_LOGO` via `spec.extraEnv` | `<static-root>/css/<logo-file>` |
| Logo image | — | `<static-root>/css/<logo-file>` |
| Menu | — | `<static-root>/templates/menu.html` |
| Header/Footer | — | `<static-root>/templates/baseline.html` |
| Tokenwizard | — | `<static-root>/templates/...` |

> **Note:** `<static-root>` is the path to the MFAOperator Python package's `static/` directory inside your container image (e.g. `/usr/lib/python3/dist-packages/privacyidea/static` or a virtualenv path). Verify it with `kubectl exec <pod> -- find / -name baseline.html 2>/dev/null`.

**Example — custom logo and page title:**

```yaml
spec:
  extraEnv:
    - name: PI_PAGE_TITLE
      value: "My Company MFA"
    - name: PI_LOGO
      value: "company-logo.png"
  customFiles:
    - configMapName: my-branding
      key: company-logo.png
      mountPath: /privacyidea/privacyidea/static/css/company-logo.png
    - configMapName: my-branding
      key: menu.html
      mountPath: /privacyidea/privacyidea/static/templates/menu.html
    - configMapName: my-branding
      key: baseline.html
      mountPath: /privacyidea/privacyidea/static/templates/baseline.html
```

```bash
# Create the ConfigMap from local files
kubectl create configmap my-branding \
  --from-file=company-logo.png \
  --from-file=menu.html \
  --from-file=baseline.html
```

Like `ldapCertificates`, the operator watches each referenced Secret/ConfigMap and triggers an automatic rolling restart when content changes.

## Deploying Certificates and Customizations

The `install.sh` script provides sub-commands to create the required Kubernetes resources from local files and optionally patch the MFAOperator CR automatically.

### install.sh sub-commands

| Command | Purpose |
|---|---|
| `./install.sh` or `./install.sh operator` | Deploy the operator (default) |
| `./install.sh certs` | Create a Secret from local cert files |
| `./install.sh customize` | Create a ConfigMap from a local directory |
| `./install.sh from-zip` | Deploy certs and customizations from a zip bundle |

### Deploying LDAP CA certificates

```bash
# Create a Secret and print the CR snippet
./install.sh certs \
  --namespace default \
  --instance my-mfaoperator \
  --secret my-ldap-ca \
  --file ./ldap-ca.pem:ldap-ca.crt \
  --file ./another-ca.pem

# Add --patch to automatically update the MFAOperator CR
./install.sh certs \
  --namespace default \
  --instance my-mfaoperator \
  --file ./ldap-ca.pem:ldap-ca.crt \
  --patch
```

The `--file PATH[:FILENAME]` option accepts an optional `:FILENAME` suffix that sets the name of the file mounted at `/etc/privacyidea/<FILENAME>`. If omitted, the file's basename is used.

### Deploying UI customizations

```bash
# Create a ConfigMap from a directory of customization files
./install.sh customize \
  --namespace default \
  --instance my-mfaoperator \
  --configmap my-branding \
  --dir ./custom-ui/ \
  --patch
```

Place a `manifest.conf` in the directory to map each filename to its container mount path (see [Zip Bundle Format](#zip-bundle-format) below).

### Zip Bundle Format

The `from-zip` command accepts a structured zip archive containing a `certs/` directory, a `customizations/` directory, or both.

```
mfaoperator-bundle.zip
├── certs/
│   ├── ldap-ca.crt           # becomes Secret key "ldap-ca.crt"
│   └── another-ca.pem        # becomes Secret key "another-ca.pem"
└── customizations/
    ├── manifest.conf         # mount path mapping (optional but recommended)
    ├── logo.png
    ├── menu.html
    └── baseline.html
```

**`customizations/manifest.conf`** — maps filenames to container mount paths:

```
# Format: filename=mountPath  (lines starting with # are comments)
logo.png=/privacyidea/privacyidea/static/css/logo.png
menu.html=/privacyidea/privacyidea/static/templates/menu.html
baseline.html=/privacyidea/privacyidea/static/templates/baseline.html
tokenwizard.html=/privacyidea/privacyidea/static/templates/tokenwizard.html
```

**Well-known defaults** — used automatically when a file is not listed in `manifest.conf`:

| Filename | Default mount path |
|---|---|
| `menu.html` | `/privacyidea/privacyidea/static/templates/menu.html` |
| `baseline.html` | `/privacyidea/privacyidea/static/templates/baseline.html` |
| `tokenwizard.html` | `/privacyidea/privacyidea/static/templates/tokenwizard.html` |
| `*.png` / `*.jpg` / `*.svg` / `*.gif` | `/privacyidea/privacyidea/static/css/<filename>` |

Files with no default and no `manifest.conf` entry are added to the ConfigMap but skipped from the CR patch (a warning is printed).

**Deploy from zip:**

```bash
./install.sh from-zip \
  --namespace default \
  --instance my-mfaoperator \
  --zip ./mfaoperator-bundle.zip \
  --patch
```

```bash
# Custom Secret/ConfigMap names
./install.sh from-zip \
  --namespace default \
  --instance my-mfaoperator \
  --zip ./mfaoperator-bundle.zip \
  --cert-secret my-ldap-ca \
  --custom-configmap my-branding \
  --patch
```

Running without `--patch` prints the CR YAML snippet to add manually. The `--patch` flag requires `python3` to be available for JSON merge operations.

## Performing Updates

### Image upgrade

```bash
kubectl patch mfaoperator my-mfaoperator --type=merge \
  -p '{"spec":{"image":"docker.io/gpappsoft/privacyidea-docker:3.9.2"}}'
```

The operator detects the image change and triggers a rolling update. Watch progress:

```bash
kubectl rollout status deployment/my-mfaoperator
```

### Schema upgrade (database migration)

After updating the image tag to a new MFAOperator version, set `PIUPDATE=true` via `extraEnv`:

```yaml
spec:
  extraEnv:
    - name: PIUPDATE
      value: "true"
```

The gpappsoft image runs `pi-manage db upgrade` when this variable is set. Remove it after the upgrade completes.

### Scale

```bash
kubectl scale mfaoperator my-mfaoperator --replicas=3
# or
kubectl patch mfaoperator my-mfaoperator --type=merge -p '{"spec":{"replicas":3}}'
```

## Status

```bash
kubectl get mfaoperator -A
# NAME             PHASE     READY   IMAGE                                      AGE
# my-mfaoperator   Running   2       gpappsoft/privacyidea-docker:latest        5m

kubectl describe mfaoperator my-mfaoperator
```

**Phases:**

| Phase | Meaning |
|---|---|
| `Pending` | Pods not yet ready |
| `Running` | All replicas healthy |
| `Updating` | Rolling update in progress |
| `Degraded` | Some replicas down |
| `Failed` | Operator hit an unrecoverable error (e.g. missing secret) |

## Building from Source

```bash
git clone https://github.com/sec73/mfa-operator
cd mfa-operator

# Build binary
make build

# Run tests
make test

# Build and push Docker image
make docker-build docker-push IMAGE_REPO=your-registry/mfa-operator

# Run locally against current kubeconfig (CRD must be installed first)
make install
make run
```

## Production Considerations

1. **Secrets management** — Use [sealed-secrets](https://github.com/bitnami-labs/sealed-secrets) or [external-secrets-operator](https://external-secrets.io/) instead of plain Secrets.
2. **External database** — Use MySQL/MariaDB or PostgreSQL for production, not SQLite.
3. **Persistent storage** — Always configure `spec.storage` with a reliable StorageClass.
4. **TLS** — Enable Ingress TLS with cert-manager.
5. **LDAP CA certificates** — Store CA certs in Secrets (preferred over ConfigMaps for consistency with other sensitive material). Rotate by updating the Secret data; the operator rolls the deployment automatically.
6. **Pod anti-affinity** — Spread replicas across nodes (see production sample).
7. **Resource limits** — Always set `spec.resources`.
8. **Audit log rotation** — The operator doesn't manage cron jobs. Use a separate CronJob to run `pi-manage audit rotate_audit --age 90` via `kubectl exec`.

