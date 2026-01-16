# Handling Self-Signed Certificates with GitLab Runner

This guide explains how to register GitLab Runners with GitLab instances that use self-signed SSL certificates or certificates from internal Certificate Authorities (CAs).

## Overview

By default, GitLab Runner validates SSL certificates against well-known Certificate Authorities. When your GitLab instance uses:

- Self-signed certificates
- Certificates from internal/corporate CAs
- Certificates with hostname mismatches

You'll encounter SSL verification errors during runner registration. This document provides secure methods to handle these scenarios.

## Quick Solution: Using --tls-ca-file

The recommended approach is to use the `--tls-ca-file` flag to specify the certificate file during registration.

### Method 1: Extract Certificate Automatically

```bash
#!/bin/bash
# Configuration
SERVER="gitlab.example.com"
PORT="443"
CERTIFICATE="/etc/gitlab-runner/certs/${SERVER}.crt"

# Create certificate directory
sudo mkdir -p $(dirname "$CERTIFICATE")

# Extract certificate from server
echo "Extracting certificate from ${SERVER}:${PORT}..."
openssl s_client -connect ${SERVER}:${PORT} -showcerts </dev/null 2>/dev/null | \
  sed -e '/-----BEGIN/,/-----END/!d' | \
  sudo tee "$CERTIFICATE" >/dev/null

# Verify certificate was extracted
if [ -s "$CERTIFICATE" ]; then
    echo "Certificate extracted successfully to $CERTIFICATE"
    echo "Certificate details:"
    openssl x509 -in "$CERTIFICATE" -text -noout | grep -E "Subject:|Issuer:|Not Before:|Not After:"
else
    echo "Error: Failed to extract certificate"
    exit 1
fi

# Register runner with custom certificate
gitlab-runner register \
  --non-interactive \
  --url "https://${SERVER}" \
  --registration-token "YOUR_TOKEN" \
  --executor "docker" \
  --docker-image "alpine:latest" \
  --description "Runner with self-signed cert" \
  --tls-ca-file="$CERTIFICATE"
```

### Method 2: Manual Certificate Extraction

If you prefer manual extraction or need to handle specific certificate chains:

```bash
# Extract certificate manually
openssl s_client -connect gitlab.example.com:443 -showcerts
```

Copy the certificate content (including `-----BEGIN CERTIFICATE-----` and `-----END CERTIFICATE-----`) to a file:

```bash
sudo mkdir -p /etc/gitlab-runner/certs
sudo nano /etc/gitlab-runner/certs/gitlab.example.com.crt
```

Then register with:

```bash
gitlab-runner register --tls-ca-file="/etc/gitlab-runner/certs/gitlab.example.com.crt"
```

### Method 3: Using Existing Certificate Files

If you already have the certificate file:

```bash
# Copy your existing certificate
sudo cp /path/to/your/certificate.crt /etc/gitlab-runner/certs/gitlab.example.com.crt

# Register runner
gitlab-runner register --tls-ca-file="/etc/gitlab-runner/certs/gitlab.example.com.crt"
```

## Advanced Certificate Handling

### Handling Certificate Chains

For certificates with intermediate CAs, you may need the full certificate chain:

```bash
# Extract full certificate chain
openssl s_client -connect gitlab.example.com:443 -showcerts </dev/null 2>/dev/null | \
  awk '/-----BEGIN CERTIFICATE-----/,/-----END CERTIFICATE-----/' > /etc/gitlab-runner/certs/gitlab.example.com.crt
```

### Multiple GitLab Instances

For multiple GitLab instances with different certificates:

```bash
# Structure your certificates
/etc/gitlab-runner/certs/
├── gitlab-prod.company.com.crt
├── gitlab-dev.company.com.crt
└── gitlab-test.company.com.crt

# Register each runner with its specific certificate
gitlab-runner register --tls-ca-file="/etc/gitlab-runner/certs/gitlab-prod.company.com.crt" --url="https://gitlab-prod.company.com"
gitlab-runner register --tls-ca-file="/etc/gitlab-runner/certs/gitlab-dev.company.com.crt" --url="https://gitlab-dev.company.com"
```

### Docker-based Runner Setup

When running GitLab Runner in Docker:

```bash
# Create certificate directory on host
mkdir -p /srv/gitlab-runner/certs

# Extract certificate
openssl s_client -connect gitlab.example.com:443 -showcerts </dev/null 2>/dev/null | \
  sed -e '/-----BEGIN/,/-----END/!d' > /srv/gitlab-runner/certs/gitlab.example.com.crt

# Run registration with volume mount
docker run --rm -it -v /srv/gitlab-runner/config:/etc/gitlab-runner -v /srv/gitlab-runner/certs:/etc/gitlab-runner/certs \
  gitlab/gitlab-runner:latest register \
  --tls-ca-file="/etc/gitlab-runner/certs/gitlab.example.com.crt" \
  --url="https://gitlab.example.com" \
  --registration-token="YOUR_TOKEN"
```

## Security Implications

### ⚠️ Security Considerations

| Approach | Security Level | Use Case | Risks |
|----------|----------------|----------|-------|
| `--tls-ca-file` | **High** | Production environments | Low - Validates specific certificate |
| Certificate pinning | **High** | High-security environments | Low - Prevents MITM attacks |
| `--tls-skip-verify` | **Low** | Development/testing only | High - No certificate validation |
| HTTP (no TLS) | **Very Low** | Local development only | Very High - No encryption |

### Best Practices

1. **Always use `--tls-ca-file` in production**
   - Provides certificate validation
   - Prevents man-in-the-middle attacks
   - Maintains encryption

2. **Verify certificate fingerprints**
   ```bash
   # Check certificate fingerprint
   openssl x509 -in /etc/gitlab-runner/certs/gitlab.example.com.crt -fingerprint -noout
   
   # Compare with server fingerprint
   echo | openssl s_client -connect gitlab.example.com:443 2>/dev/null | \
     openssl x509 -fingerprint -noout
   ```

3. **Regularly update certificates**
   - Monitor certificate expiration dates
   - Update runner configurations when certificates change
   - Implement certificate rotation procedures

4. **Secure certificate storage**
   ```bash
   # Set appropriate permissions
   sudo chmod 644 /etc/gitlab-runner/certs/*.crt
   sudo chown root:root /etc/gitlab-runner/certs/*.crt
   ```

### What NOT to do

❌ **Never use these approaches in production:**

```bash
# DON'T: Skip TLS verification entirely
gitlab-runner register --tls-skip-verify  # This option doesn't exist anymore

# DON'T: Use HTTP in production
gitlab-runner register --url="http://gitlab.example.com"

# DON'T: Ignore certificate warnings
curl -k https://gitlab.example.com  # The -k flag is dangerous
```

## Troubleshooting

### Common Issues

#### Issue: "certificate signed by unknown authority"

```bash
# Solution: Extract and use the certificate
openssl s_client -connect gitlab.example.com:443 -showcerts </dev/null 2>/dev/null | \
  sed -e '/-----BEGIN/,/-----END/!d' > /tmp/gitlab.crt
gitlab-runner register --tls-ca-file="/tmp/gitlab.crt"
```

#### Issue: "x509: certificate is valid for X, not Y"

This occurs when the certificate's Common Name (CN) or Subject Alternative Name (SAN) doesn't match your GitLab URL.

```bash
# Check certificate details
openssl x509 -in /etc/gitlab-runner/certs/gitlab.example.com.crt -text -noout | grep -A1 "Subject Alternative Name"

# Options:
# 1. Use the correct hostname from the certificate
# 2. Get a certificate with the correct SAN entries
# 3. Use --tls-ca-file with the existing certificate (accepts hostname mismatch)
```

#### Issue: "certificate has expired"

```bash
# Check certificate expiration
openssl x509 -in /etc/gitlab-runner/certs/gitlab.example.com.crt -dates -noout

# Solution: Get updated certificate
openssl s_client -connect gitlab.example.com:443 -showcerts </dev/null 2>/dev/null | \
  sed -e '/-----BEGIN/,/-----END/!d' > /etc/gitlab-runner/certs/gitlab.example.com.crt
```

#### Issue: Empty or invalid certificate file

```bash
# Verify certificate file
file /etc/gitlab-runner/certs/gitlab.example.com.crt
openssl x509 -in /etc/gitlab-runner/certs/gitlab.example.com.crt -text -noout

# Re-extract if invalid
rm /etc/gitlab-runner/certs/gitlab.example.com.crt
openssl s_client -connect gitlab.example.com:443 -showcerts </dev/null 2>/dev/null | \
  sed -e '/-----BEGIN/,/-----END/!d' > /etc/gitlab-runner/certs/gitlab.example.com.crt
```

### Debugging Certificate Issues

```bash
# Test SSL connection
openssl s_client -connect gitlab.example.com:443 -verify_return_error

# Check certificate chain
openssl s_client -connect gitlab.example.com:443 -showcerts -verify 5

# Verify certificate against CA file
openssl verify -CAfile /etc/gitlab-runner/certs/gitlab.example.com.crt /etc/gitlab-runner/certs/gitlab.example.com.crt

# Test with curl
curl -v --cacert /etc/gitlab-runner/certs/gitlab.example.com.crt https://gitlab.example.com/api/v4/version
```

## Environment-Specific Examples

### Corporate Environment with Internal CA

```bash
# If you have access to your corporate CA certificate
sudo cp /path/to/corporate-ca.crt /etc/gitlab-runner/certs/
gitlab-runner register --tls-ca-file="/etc/gitlab-runner/certs/corporate-ca.crt"
```

### Home Lab with Self-Signed Certificate

```bash
# For home lab environments
SERVER="gitlab.homelab.local"
openssl s_client -connect ${SERVER}:443 -showcerts </dev/null 2>/dev/null | \
  sed -e '/-----BEGIN/,/-----END/!d' > /etc/gitlab-runner/certs/${SERVER}.crt

gitlab-runner register \
  --url="https://${SERVER}" \
  --tls-ca-file="/etc/gitlab-runner/certs/${SERVER}.crt" \
  --registration-token="YOUR_TOKEN" \
  --executor="shell" \
  --description="Home lab runner"
```

### Kubernetes Environment

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: gitlab-runner-certs
data:
  gitlab.example.com.crt: |
    -----BEGIN CERTIFICATE-----
    [Your certificate content here]
    -----END CERTIFICATE-----
---
apiVersion: v1
kind: Pod
spec:
  containers:
  - name: gitlab-runner
    image: gitlab/gitlab-runner:latest
    volumeMounts:
    - name: certs
      mountPath: /etc/gitlab-runner/certs
      readOnly: true
  volumes:
  - name: certs
    configMap:
      name: gitlab-runner-certs
```

## Migration from Legacy Options

If you previously used `--tls-skip-verify` (which has been removed), migrate to the secure approach:

```bash
# OLD (insecure, no longer available):
# gitlab-runner register --tls-skip-verify

# NEW (secure):
# 1. Extract certificate
openssl s_client -connect gitlab.example.com:443 -showcerts </dev/null 2>/dev/null | \
  sed -e '/-----BEGIN/,/-----END/!d' > /etc/gitlab-runner/certs/gitlab.example.com.crt

# 2. Register with certificate
gitlab-runner register --tls-ca-file="/etc/gitlab-runner/certs/gitlab.example.com.crt"
```

## Automation Scripts

### Complete Registration Script

```bash
#!/bin/bash
# GitLab Runner Registration with Self-Signed Certificate Support
# Usage: ./register-runner.sh <gitlab-url> <registration-token> <runner-name>

set -e

GITLAB_URL="$1"
REGISTRATION_TOKEN="$2"
RUNNER_NAME="$3"

if [ $# -ne 3 ]; then
    echo "Usage: $0 <gitlab-url> <registration-token> <runner-name>"
    echo "Example: $0 https://gitlab.example.com glrt-xxxxxxxxxxxx my-runner"
    exit 1
fi

# Extract hostname from URL
HOSTNAME=$(echo "$GITLAB_URL" | sed -e 's|^https\?://||' -e 's|/.*||')
PORT="443"
CERT_DIR="/etc/gitlab-runner/certs"
CERT_FILE="$CERT_DIR/$HOSTNAME.crt"

echo "Setting up GitLab Runner for $GITLAB_URL"
echo "Hostname: $HOSTNAME"
echo "Certificate will be stored at: $CERT_FILE"

# Create certificate directory
sudo mkdir -p "$CERT_DIR"

# Extract certificate
echo "Extracting certificate from $HOSTNAME:$PORT..."
if openssl s_client -connect "$HOSTNAME:$PORT" -showcerts </dev/null 2>/dev/null | \
   sed -e '/-----BEGIN/,/-----END/!d' | sudo tee "$CERT_FILE" >/dev/null; then
    echo "Certificate extracted successfully"
else
    echo "Failed to extract certificate"
    exit 1
fi

# Verify certificate
if openssl x509 -in "$CERT_FILE" -text -noout >/dev/null 2>&1; then
    echo "Certificate validation: OK"
    echo "Certificate details:"
    openssl x509 -in "$CERT_FILE" -subject -issuer -dates -noout
else
    echo "Certificate validation: FAILED"
    exit 1
fi

# Register runner
echo "Registering GitLab Runner..."
gitlab-runner register \
    --non-interactive \
    --url="$GITLAB_URL" \
    --registration-token="$REGISTRATION_TOKEN" \
    --name="$RUNNER_NAME" \
    --executor="docker" \
    --docker-image="alpine:latest" \
    --tls-ca-file="$CERT_FILE"

echo "Runner registration completed successfully!"
echo "Certificate stored at: $CERT_FILE"
echo "Runner name: $RUNNER_NAME"
```

### Certificate Monitoring Script

```bash
#!/bin/bash
# Monitor certificate expiration for GitLab Runners
# Usage: ./check-certs.sh

CERT_DIR="/etc/gitlab-runner/certs"
WARN_DAYS=30

if [ ! -d "$CERT_DIR" ]; then
    echo "Certificate directory $CERT_DIR not found"
    exit 1
fi

echo "Checking GitLab Runner certificates in $CERT_DIR"
echo "Warning threshold: $WARN_DAYS days"
echo

for cert_file in "$CERT_DIR"/*.crt; do
    if [ ! -f "$cert_file" ]; then
        continue
    fi
    
    hostname=$(basename "$cert_file" .crt)
    echo "Checking certificate for $hostname..."
    
    # Get expiration date
    exp_date=$(openssl x509 -in "$cert_file" -enddate -noout | cut -d= -f2)
    exp_epoch=$(date -d "$exp_date" +%s)
    current_epoch=$(date +%s)
    days_until_exp=$(( (exp_epoch - current_epoch) / 86400 ))
    
    if [ $days_until_exp -lt 0 ]; then
        echo "  ❌ EXPIRED $(-days_until_exp) days ago"
    elif [ $days_until_exp -lt $WARN_DAYS ]; then
        echo "  ⚠️  EXPIRES in $days_until_exp days"
    else
        echo "  ✅ Valid for $days_until_exp days"
    fi
    
    echo "     Expires: $exp_date"
    echo
done
```

## Related Documentation

- [GitLab Runner Configuration](../configuration/README.md)
- [Advanced Configuration](../configuration/advanced-configuration.md)
- [Docker Executor](../executors/docker.md)
- [Kubernetes Executor](../executors/kubernetes.md)

## Support

If you continue to experience issues with self-signed certificates:

1. Check the [troubleshooting section](#troubleshooting) above
2. Verify your certificate extraction process
3. Test SSL connectivity manually with `openssl s_client`
4. Review GitLab Runner logs for specific error messages
5. Consider using a proper CA-signed certificate if possible

For additional help, please refer to the [GitLab Runner documentation](https://docs.gitlab.com/runner/) or open an issue in the [GitLab Runner project](https://gitlab.com/gitlab-org/gitlab-runner/-/issues).