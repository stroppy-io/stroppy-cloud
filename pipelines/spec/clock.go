package spec

// ClockSyncScript keeps a distributed database node's clock tight. The cloud
// image runs systemd-timesyncd, which slews slowly and lets a loaded node
// drift past CockroachDB's offset budget (the node then kills itself). chrony
// with makestep steps the clock back into line at once; only one time service
// runs, as CockroachDB's production checklist asks.
//
// doc: docs.cockroachlabs.com/docs/stable/recommended-production-settings#clock-synchronization
func ClockSyncScript() string {
	return `set -e
if command -v apt-get >/dev/null 2>&1; then
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -qq
  apt-get install -y -qq chrony
fi
systemctl disable --now systemd-timesyncd 2>/dev/null || true
mkdir -p /etc/chrony/conf.d
cat > /etc/chrony/conf.d/stroppy.conf <<'CHRONY'
# Step the clock instead of slewing when it drifts: a CockroachDB node kills
# itself past 80% of --max-offset, and a slow slew under load gets there.
makestep 0.1 3
CHRONY
systemctl enable --now chrony 2>/dev/null || systemctl enable --now chronyd 2>/dev/null || true
chronyc makestep 2>/dev/null || true
`
}
