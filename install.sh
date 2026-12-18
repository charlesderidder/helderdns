#!/usr/bin/env bash
# HelderDNS — start als root op Proxmox VE óf in een Debian 13 LXC.
# De enige installatiecode die op de hypervisor draait, staat in dit bestand.
# Voor een gecontroleerde lokale checkout: bash ./install.sh --local
# Alleen het Proxmox-menu installeren: bash ./install.sh --install-menu
set -Eeuo pipefail
umask 077
export LC_ALL=C
REPO=charlesderidder/helderdns
REF=${HD_REF:-main}
TEMP=''
CREATED=''

say() { printf '\n  [HelderDNS] %s\n' "$*"; }
die() { printf '\n  Fout: %s\n' "$*" >&2; exit 1; }
cleanup() {
    local rc=$?
    if [[ -n $TEMP && $TEMP == /var/tmp/helderdns.* ]]; then rm -rf -- "$TEMP"; fi
    if ((rc != 0)) && [[ -n $CREATED ]]; then
        printf '\n  Container %s is behouden. Los de fout op en voer de installatie IN deze container opnieuw uit.\n  Open de container met: pct enter %s\n' "$CREATED" "$CREATED" >&2
    fi
}
check_lxc() {
    [[ $(systemd-detect-virt --container 2>/dev/null || true) == lxc ]] || die 'Voer dit uit op een Proxmox VE-node of in een eigen Debian 13 LXC, niet op een gewone host.'
    # shellcheck disable=SC1091
    . /etc/os-release
    [[ ${ID:-} == debian && ${VERSION_ID:-} == 13 ]] || die 'Deze installatie vereist een Debian 13 (trixie) LXC.'
    [[ -d /run/systemd/system ]] || die 'Start eerst systemd in de container.'
}
get_source() {
    local mode=$1 src
    if [[ $mode == --local ]]; then
        src=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
        [[ -f $src/go.mod && -f $src/scripts/install-lxc.sh ]] || die 'Gebruik --local vanuit de uitgepakte projectmap.'
        say 'Gebruik de lokale broncode.'
        (cd "$src" && tar -czf "$TEMP/project.tar.gz" --transform='s,^,helderdns/,' go.mod go.sum ./*.go web extensie scripts)
    else
        [[ $REF =~ ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$ ]] || die 'Ongeldige HD_REF. Gebruik een tag, eenvoudige branchnaam of commit-hash.'
        say "Haal broncode op: github.com/$REPO ($REF)"
        curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 --connect-timeout 15 --max-time 180 \
             "https://codeload.github.com/$REPO/tar.gz/$REF" -o "$TEMP/project.tar.gz" || die 'Download mislukt. Staat de openbare repository op GitHub en klopt de gekozen versie?'
    fi
    tar -tzf "$TEMP/project.tar.gz" > "$TEMP/files"
    grep -Eq '^[^/]+/scripts/install-lxc\.sh$' "$TEMP/files" || die 'Onverwacht archief. Zet de projectbestanden in de hoofdmap van de repository.'
}
# pvesm status: Name, Type, Status, Total (KiB), Used, Available, %.
choose_storage() {
    local content=$1 wanted=$2 prefer=$3 needed=$4 rows name
    rows=$(pvesm status --enabled 1 --content "$content")
    name=$(awk -v want="$wanted" -v first="$prefer" -v need="$needed" '
      $3=="active" && ($6+0)>=need && (want=="" || $1==want) {
        if ($1==first) best=$1
        if ($6+0>available) { available=$6+0; largest=$1 }
      }
      END{print best!="" ? best : largest}' <<<"$rows")
    [[ -n $name ]] || die "Geen actieve opslag voor $content met genoeg vrije ruimte. Controleer HD_STORAGE of HD_TEMPLATES."
    printf '%s\n' "$name"
}
valid_ipv4() {
    local ip=$1 part
    [[ $ip =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || return 1
    local IFS=.
    for part in $ip; do ((10#$part <= 255)) || return 1; done
}
install_proxmox_menu() {
    local entry proxy_entry existing
    entry=$(awk '/^[^/]+\/scripts\/helderdns-menu-proxmox$/ {print; exit}' "$TEMP/files")
    [[ -n $entry ]] || die 'Het Proxmox-menu ontbreekt in de broncode.'
    tar -xOf "$TEMP/project.tar.gz" "$entry" > "$TEMP/helderdns-menu-proxmox"
    install -d -m 0755 /usr/local/sbin
    install -o root -g root -m 0755 "$TEMP/helderdns-menu-proxmox" /usr/local/sbin/helderdns-menu
    proxy_entry=$(awk '/^[^/]+\/scripts\/helderdns-proxmox$/ {print; exit}' "$TEMP/files")
    [[ -n $proxy_entry ]] || die 'De Proxmox-opdracht ontbreekt in de broncode.'
    tar -xOf "$TEMP/project.tar.gz" "$proxy_entry" > "$TEMP/helderdns-proxmox"
    if [[ ! -e /usr/local/sbin/helderdns ]]; then
        install -o root -g root -m 0755 "$TEMP/helderdns-proxmox" /usr/local/sbin/helderdns
    elif grep -Fq 'Small, non-interactive HelderDNS proxy for a Proxmox VE node shell' /usr/local/sbin/helderdns; then
        install -o root -g root -m 0755 "$TEMP/helderdns-proxmox" /usr/local/sbin/helderdns
    else
        say 'Een bestaand commando helderdns blijft onaangeraakt; gebruik helderdns-menu of pct exec voor directe opdrachten.'
    fi
    existing=$(command -v update 2>/dev/null || true)
    if [[ -n $existing && $existing != /usr/local/sbin/update ]] && ! grep -Fq 'Interactive HelderDNS maintenance menu from a Proxmox VE node shell' "$existing" 2>/dev/null; then
        say "Het bestaande commando update blijft onaangeraakt. Gebruik /usr/local/sbin/helderdns-menu."
        return 0
    fi
    if [[ -e /usr/local/sbin/update ]] && ! grep -Fq 'Interactive HelderDNS maintenance menu from a Proxmox VE node shell' /usr/local/sbin/update; then
        say 'Het bestaande /usr/local/sbin/update blijft onaangeraakt. Gebruik /usr/local/sbin/helderdns-menu.'
        return 0
    fi
    install -o root -g root -m 0755 "$TEMP/helderdns-menu-proxmox" /usr/local/sbin/update
    say 'Proxmox-menu geïnstalleerd: voer update uit (of helderdns-menu).'
}
make_lxc() {
    local id disk templates template bridge ip gw net dns vlan tmp deadline ready=0
    bridge=${HD_BRIDGE:-vmbr0}; ip=${HD_IP:-dhcp}; gw=${HD_GW:-}; vlan=${HD_VLAN:-}; dns=${HD_BOOT_DNS:-9.9.9.9}
    [[ $(uname -m) == x86_64 ]] || die 'De automatische PVE-helper kiest een amd64-template.'
    if [[ ! $bridge =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,14}$ ]] || ! ip link show dev "$bridge" >/dev/null 2>&1; then
        die 'Netwerkbridge ontbreekt. Geef HD_BRIDGE op.'
    fi
    valid_ipv4 "$dns" || die 'HD_BOOT_DNS moet een bruikbaar, onafhankelijk IPv4-DNS-adres zijn.'
    net="name=eth0,bridge=$bridge,type=veth,ip=$ip"
    if [[ $ip != dhcp ]]; then
        if [[ ! $ip =~ /([1-9]|[12][0-9]|3[0-2])$ ]] || ! valid_ipv4 "${ip%/*}" || ! valid_ipv4 "$gw"; then
            die 'Gebruik HD_IP=192.168.178.10/24 en HD_GW=192.168.178.1 met passende vrije adressen.'
        fi
        [[ ${ip%/*} != "$dns" && ${ip%/*} != "$gw" ]] || die 'Het IP-adres van de LXC moet uniek zijn.'
        net+=",gw=$gw"
    elif [[ -n $gw ]]; then die 'Bij DHCP is HD_GW niet nodig.'; fi
    if [[ -n $vlan ]]; then
        if [[ ! $vlan =~ ^[1-9][0-9]{0,3}$ ]] || ((vlan>4094)); then die 'Ongeldige VLAN-tag.'; fi
        net+=",tag=$vlan"
    fi
    if pct list | awk 'NR>1 && $NF=="helderdns" {found=1} END{exit !found}'; then
        die 'Er staat al een CT met de naam helderdns op deze node. Voer updates IN de bestaande container uit.'
    fi
    id=${HD_CTID:-$(pvesh get /cluster/nextid)}
    [[ $id =~ ^[1-9][0-9]{2,8}$ ]] || die 'Ongeldig containernummer.'
    pvesh get /cluster/nextid --vmid "$id" >/dev/null || die "CTID $id is niet beschikbaar."
    disk=$(choose_storage rootdir "${HD_STORAGE:-}" local-lvm 6291456)
    templates=$(choose_storage vztmpl "${HD_TEMPLATES:-}" local 262144)
    say "Zoek het Debian 13-template op $templates."
    pveam update
    template=$(pveam available --section system | awk '$2 ~ /^debian-13-standard_.*_amd64\.tar\.(zst|xz|gz)$/ {print $2}' | sort -V | tail -1)
    [[ -n $template ]] || die 'Geen Debian 13-standard amd64 gevonden. Werk Proxmox VE en de templatelijst bij.'
    if ! pveam list "$templates" | awk -v path="$templates:vztmpl/$template" '$1==path {found=1} END{exit !found}'; then
        pveam download "$templates" "$template"
    fi
    say "Maak onprivileged LXC $id (2 cores, 1536 MiB RAM, 6 GiB op $disk, $bridge, $ip)."
    # pct create extracts Debian templates. A restrictive inherited umask can leave
    # /etc at 0700 (tar may create it before its archived directory entry), which
    # prevents APT's _apt user from reading /etc/resolv.conf. Use normal extraction
    # permissions for this subprocess only; keep the installer's temp files private.
    (
        umask 022
        pct create "$id" "$templates:vztmpl/$template" --hostname helderdns --ostype debian --unprivileged 1 \
            --features nesting=1,keyctl=1 --rootfs "$disk:6" --cores 2 --memory 1536 --swap 512 --net0 "$net" --nameserver "$dns" \
            --onboot 1 --description 'HelderDNS - lokaal DNS-filter met HTTPS-beheer op poort 8443.'
    )
    CREATED=$id
    pct start "$id"
    say 'Wacht op systemd en het IPv4-adres van de container.'
    deadline=$((SECONDS+120))
    while ((SECONDS<deadline)); do
        if timeout 8 pct exec "$id" --keep-env 0 -- sh -c 'test -d /run/systemd/system && hostname -I | grep -Eq "(^| )[0-9]+\."' >/dev/null 2>&1; then ready=1; break; fi
        sleep 2
    done
    ((ready)) || die 'Geen IPv4-adres ontvangen. Controleer de bridge, DHCP-server en eventuele VLAN-tag.'
    tmp=$(pct exec "$id" --keep-env 0 -- mktemp -d /var/tmp/helderdns.XXXXXXXX)
    [[ $tmp =~ ^/var/tmp/helderdns\.[a-zA-Z0-9]+$ ]] || die 'Geen veilige werkmap in de LXC.'
    pct push "$id" "$TEMP/project.tar.gz" "$tmp/project.tar.gz" --perms 0600
    # The quoted block is interpreted only in the new container.
    # shellcheck disable=SC2016
    pct exec "$id" --keep-env 0 -- env "HD_LAN=${HD_LAN:-}" "HD_ADMIN=${HD_ADMIN:-}" "HD_BLOCK_IP=${HD_BLOCK_IP:-}" bash -ec '
        dir=$1
        trap '\''rm -rf -- "$dir"'\'' EXIT
        tar -xzf "$dir/project.tar.gz" --strip-components=1 --no-same-owner --no-same-permissions -C "$dir"
        bash "$dir/scripts/install-lxc.sh"
    ' -- "$tmp"
    install_proxmox_menu
    say "Gereed. CT $id start mee met de node. Beheershell: pct enter $id"
    if [[ $ip == dhcp ]]; then printf '  Maak de DHCP-lease van deze LXC eerst statisch op de MikroTik.\n'; fi
}
main() {
    [[ $EUID == 0 ]] || die 'Start deze opdracht als root.'
    [[ $# == 0 || ( $# == 1 && ( $1 == --local || $1 == --install-menu ) ) ]] || die 'Gebruik: bash install.sh [--local|--install-menu]'
    local mode=lxc menu_only=0 source_mode=${1:-}
    if [[ ${1:-} == --install-menu ]]; then menu_only=1; source_mode=''; fi
    if [[ -d /etc/pve ]] && command -v pct >/dev/null && command -v pveam >/dev/null; then
        mode=pve
        command -v curl >/dev/null || die 'Installeer eerst curl op deze node.'
    else
        ((menu_only==0)) || die '--install-menu werkt alleen op een Proxmox VE-node.'
        check_lxc
        if ! command -v curl >/dev/null || [[ ! -s /etc/ssl/certs/ca-certificates.crt ]]; then
            export DEBIAN_FRONTEND=noninteractive
            apt-get -o Acquire::Retries=3 -o APT::Update::Error-Mode=any update
            apt-get -y --no-install-recommends install ca-certificates curl
        fi
    fi
    exec 9>/run/helderdns-installer.lock
    flock -n 9 || die 'Er loopt al een installatie.'
    TEMP=$(mktemp -d /var/tmp/helderdns.XXXXXXXX)
    trap cleanup EXIT
    get_source "$source_mode"
    if ((menu_only)); then
        install_proxmox_menu
        return 0
    fi
    if [[ $mode == pve ]]; then
        make_lxc
    else
        tar -xzf "$TEMP/project.tar.gz" --strip-components=1 --no-same-owner --no-same-permissions -C "$TEMP"
        bash "$TEMP/scripts/install-lxc.sh"
    fi
}
# Call only at the end; an interrupted download must never run a partial body.
if [[ ${BASH_SOURCE[0]:-$0} == "$0" ]]; then main "$@" </dev/null; fi
