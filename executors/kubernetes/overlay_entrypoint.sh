#!/bin/sh
set -eu

# 0. Make the root mount tree private. pivot_root(2) returns EINVAL if the
# new root's parent mount has shared (MS_SHARED) propagation, which the
# container runtime (containerd/CRI-O) does not guarantee against. Recursively
# switching to private propagation prevents that failure. See pivot_root(2).
mount --make-rprivate /

# 1. Create overlay directory tree
mkdir -p /persist/upper /persist/work /persist/merged

# 2. Check for image drift and persist current image tag
if [ -n "${SUSPEND_IMAGE_TAG:-}" ]; then
  if [ -f /persist/.image-tag ]; then
    stored=$(cat /persist/.image-tag)
    if [ "$stored" != "$SUSPEND_IMAGE_TAG" ]; then
      echo "warning: image tag changed from '$stored' to '$SUSPEND_IMAGE_TAG' — drift may cause failures" >&2
    fi
  fi
  printf '%s' "$SUSPEND_IMAGE_TAG" > /persist/.image-tag
fi

# 3. Mount overlayfs
mount -t overlay overlay \
  -o lowerdir=/,upperdir=/persist/upper,workdir=/persist/work \
  /persist/merged

# 4. Bind-mount kernel pseudo-filesystems
mount --rbind /proc /persist/merged/proc
mount --rbind /sys  /persist/merged/sys
mount --rbind /dev  /persist/merged/dev

# 5. Bind-mount kubelet networking files
mount --bind /etc/resolv.conf /persist/merged/etc/resolv.conf
mount --bind /etc/hosts       /persist/merged/etc/hosts
mount --bind /etc/hostname    /persist/merged/etc/hostname

# 6. Bind-mount /persist into merged to prevent overlay recursion on upper/work dirs
mkdir -p /persist/merged/persist
mount --bind /persist /persist/merged/persist

# 7. Bind-mount runner-managed shared volumes to bypass the overlay.
# Without this, writes from the build container go to the overlay upper layer
# and the helper container (separate mount namespace) reads the emptyDir directly,
# seeing nothing. Each path must be bind-rebound so both containers share the
# same underlying storage.
#
# The runner passes the exact paths it resolved (honoring a custom builds_dir,
# scripts_base_dir, and logs_base_dir) via env vars. The builds directory is the
# PVC subPath mount and always exists; scripts/logs are kubelet-mounted emptyDirs.
# Falling back to the legacy defaults keeps the script usable if the runner ever
# omits a var. The [ -d ] guard is a defensive no-op in practice.
builds_dir="${SUSPEND_BUILDS_DIR:-/builds}"
if [ -d "$builds_dir" ]; then
  mkdir -p "/persist/merged${builds_dir}"
  mount --bind "$builds_dir" "/persist/merged${builds_dir}"
fi

# Service data path: when a service container has suspend_data_path configured,
# the PVC subPath is bind-mounted at that path before the overlay runs. Without
# this explicit rebind, pivot_root makes the new root the overlay merged view
# and the original PVC bind mount is no longer reachable — the service sees an
# empty directory from the container image instead of the persisted data.
service_data="${SUSPEND_SERVICE_DATA_PATH:-}"
if [ -n "$service_data" ] && [ -d "$service_data" ]; then
  mkdir -p "/persist/merged${service_data}"
  mount --bind "$service_data" "/persist/merged${service_data}"
fi

for d in "${SUSPEND_SCRIPTS_DIR:-}" "${SUSPEND_LOGS_DIR:-}"; do
  [ -n "$d" ] && [ -d "$d" ] && mkdir -p "/persist/merged$d" && mount --bind "$d" "/persist/merged$d"
done

# 8. pivot_root into the overlay
mkdir -p /persist/merged/.old_root
pivot_root /persist/merged /persist/merged/.old_root

# 9. Lazily unmount the old root. A lazy unmount detaches the mount point
# immediately but keeps the underlying filesystem accessible until every open
# file descriptor referencing it is closed, avoiding EBUSY from FDs still open
# in the old root at this point.
umount -l /.old_root 2>/dev/null || true

# 10. Execute the provided command
exec "$@"
