#!/usr/bin/env bash
# Offline contract tests. No Proxmox, root, apt or network access required.
set -Eeuo pipefail
cd "$(dirname "$0")/.."
ROOT=$PWD
# shellcheck source=install.sh
source ./install.sh
TEMP=$(mktemp -d)
trap 'rm -rf -- "$TEMP"' EXIT
get_source --local
mkdir "$TEMP/extract"
tar -xzf "$TEMP/project.tar.gz" --strip-components=1 --no-same-owner --no-same-permissions -C "$TEMP/extract"
for path in go.mod go.sum main.go scripts/install-lxc.sh scripts/helderdns-update scripts/helderdns-menu-lxc scripts/helderdns-menu-proxmox scripts/helderdns-proxmox scripts/helderdns.service extensie/manifest.json web/inter.woff2; do
    cmp "$path" "$TEMP/extract/$path"
done
# All host utilities are replaced by shell functions; verify their arguments.
uname(){ printf 'x86_64\n'; }
ip(){ [[ $* == 'link show dev vmbr0' || $* == 'link show dev vmbr1' ]]; }
pvesh(){
    case "$*" in
        'get /cluster/nextid') echo 137 ;;
        'get /cluster/nextid --vmid 137' | 'get /cluster/nextid --vmid 401') return 0 ;;
        *) return 1 ;;
    esac
}
pvesm(){
    printf 'Name Type Status Total Used Available %%\n'
    case "$*" in
        'status --enabled 1 --content rootdir')
            printf 'local-lvm lvmthin active 24000000 100000 23900000 1%%\ndata zfspool active 96000000 400000 95600000 1%%\nwrong dir inactive 100000000 0 100000000 0%%\n' ;;
        'status --enabled 1 --content vztmpl') printf 'local dir active 12000000 1000000 11000000 9%%\n' ;;
        *) return 1 ;;
    esac
}
pveam(){
    case "$*" in
        'update' | 'list local') return 0 ;;
        'available --section system') printf 'system debian-12-standard_12.11-1_amd64.tar.zst amd64\nsystem debian-13-standard_13.9-1_amd64.tar.zst amd64\nsystem debian-13-standard_13.10-1_amd64.tar.zst amd64\n' ;;
        'download local debian-13-standard_13.10-1_amd64.tar.zst') return 0 ;;
        *) return 1 ;;
    esac
}
timeout(){ shift; "$@"; }
pct(){
    case $1 in
        list) echo 'VMID Status Lock Name' ;;
        create)
            [[ $(umask) == 0022 ]] || { echo "pct create umask was $(umask), expected 0022" >&2; return 1; }
            printf '%s\n' "$*" > "$TEMP/create"
            ;;
        start) return 0 ;;
        push) [[ $3 == "$TEMP/project.tar.gz" && $4 == /var/tmp/helderdns.mock1234/project.tar.gz ]] ;;
        exec)
            shift 2
            [[ $1 == --keep-env && $2 == 0 && $3 == -- ]]
            shift 3
            case $1 in
                sh) return 0 ;;
                mktemp) echo /var/tmp/helderdns.mock1234 ;;
                env) [[ $5 == bash && $6 == -ec && $9 == /var/tmp/helderdns.mock1234 ]]; bash -n -c "$7" ;;
                *) return 1 ;;
            esac ;;
        *) return 1 ;;
    esac
}
install_proxmox_menu(){ :; } # Keep the offline harness from writing to the host PATH.
unset HD_CTID HD_IP HD_STORAGE HD_TEMPLATES HD_BRIDGE HD_GW HD_VLAN HD_BOOT_DNS
make_lxc >/dev/null
grep -Fq 'create 137 local:vztmpl/debian-13-standard_13.10-1_amd64.tar.zst' "$TEMP/create"
grep -Fq 'install_proxmox_menu' "$ROOT/install.sh"
grep -Fq -- '--install-menu' "$ROOT/install.sh"
menu_entry=$(awk '/^[^/]+\/scripts\/helderdns-menu-proxmox$/ {print; exit}' "$TEMP/files")
tar -xOf "$TEMP/project.tar.gz" "$menu_entry" > "$TEMP/menu-proxmox"
cmp "$ROOT/scripts/helderdns-menu-proxmox" "$TEMP/menu-proxmox"
grep -Fq 'block-ca-fingerprint' "$ROOT/scripts/helderdns-proxmox"
grep -Fq 'helderdns-proxmox' "$ROOT/install.sh"
grep -Fq "install -o root -g root -m 0755 \"\$DIR/scripts/helderdns-update\" /usr/local/bin/helderdns-update" "$ROOT/scripts/install-lxc.sh"
grep -Fq 'old-auth' "$ROOT/scripts/install-lxc.sh"
grep -Fq 'reset-login' "$ROOT/installatie.md"
grep -Fq 'helderdns-update' "$ROOT/README.md"
grep -Fq "codeload.github.com/\$REPO/tar.gz/\$HD_BUILD_COMMIT" "$ROOT/scripts/helderdns-update"
# shellcheck disable=SC2016 # The test matches a literal shell expression in the updater.
grep -Fq 'source_version "$latest_tag"' "$ROOT/scripts/helderdns-update"
grep -Fq 'downgrade geweigerd' "$ROOT/scripts/helderdns-update"
grep -Fq 'write_progress succeeded complete 100' "$ROOT/scripts/helderdns-update"
grep -Fq 'update_progress selftest 94' "$ROOT/scripts/install-lxc.sh"
bash -n "$ROOT/scripts/helderdns-update"
(
    # Exercise the Git resolver without executing the root-only update.
    # shellcheck disable=SC1090
    source <(sed -n '/^load_refs()/,/^main()/p' "$ROOT/scripts/helderdns-update" | head -n -1)
    REPO=example/test
    export REPO
    curl() {
        [[ $* == *'info/refs?service=git-upload-pack' ]] || return 1
        printf '003e%040d refs/tags/v1.8.0\n0041%040d refs/tags/v1.8.0^{}\n003d%040d refs/heads/main\n' 1 2 3
    }
    load_refs
    [[ $(commit_sha v1.8.0) == "$(printf '%040d' 2)" ]]
    [[ $(commit_sha main) == "$(printf '%040d' 3)" ]]
    [[ -z $(commit_sha missing) ]]
)
bash -n "$ROOT/scripts/install-lxc.sh"
grep -Fq 'reset-login' "$ROOT/scripts/helderdns-menu-lxc"
grep -Fq "pct exec \"\$id\" -- /usr/local/bin/helderdns reset-login" "$ROOT/scripts/helderdns-menu-proxmox"
if grep -Eq 'pct (destroy|create)' "$ROOT/scripts/helderdns-update" "$ROOT/scripts/helderdns-menu-proxmox"; then echo 'maintenance menu must never recreate or destroy the LXC' >&2; exit 1; fi
grep -Fq -- '--unprivileged 1 --features nesting=1,keyctl=1 --rootfs local-lvm:6' "$TEMP/create"
grep -Fq 'bridge=vmbr0,type=veth,ip=dhcp' "$TEMP/create"
HD_CTID=401 HD_IP=192.168.178.10/24 HD_GW=192.168.178.1 HD_VLAN=30 HD_BRIDGE=vmbr1 HD_STORAGE=data make_lxc >/dev/null
grep -Fq 'create 401 ' "$TEMP/create"
grep -Fq -- '--rootfs data:6' "$TEMP/create"
grep -Fq 'bridge=vmbr1,type=veth,ip=192.168.178.10/24,gw=192.168.178.1,tag=30' "$TEMP/create"
if valid_ipv4 192.168.0.256; then exit 1; fi
if (HD_IP=192.168.178.1/24 HD_GW=192.168.178.1 make_lxc) >/dev/null 2>&1; then exit 1; fi
if (HD_CTID=999 make_lxc) >/dev/null 2>&1; then exit 1; fi
echo 'OK: source archive, mocked pct, template/storage selection, DHCP, static IP, VLAN, invalid input.'
