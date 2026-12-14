#!/usr/bin/env bash
# Alleen in de container. Bewaar instellingen en historie bij herinstalleren.
set -Eeuo pipefail
umask 077
export LC_ALL=C DEBIAN_FRONTEND=noninteractive
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)
DATA=/var/lib/helderdns
BIN=/usr/local/bin/helderdns
UNIT=/etc/systemd/system/helderdns.service
ENVFILE=/etc/default/helderdns
BUILD=''; BACKUP=''; SWITCH=0; RUNNING=0
say() { printf '\n  [HelderDNS] %s\n' "$*"; }
update_progress() {
    [[ -n ${HD_UPDATE_STATUS_FILE:-} && -d $DATA && $(id -u helderdns 2>/dev/null || true) =~ ^[0-9]+$ ]] || return 0
    local phase=$1 progress=$2 message=$3 target=${HD_REF:-latest} tmp
    [[ $target =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$ ]] || target=unknown
    tmp=$(mktemp "$DATA/.update-status.XXXXXXXX") || return 0
    printf '{"state":"running","phase":"%s","progress":%s,"message":"%s","target":"%s","updatedAt":%s}\n' "$phase" "$progress" "$message" "$target" "$(date +%s)" > "$tmp"
    if chown helderdns:helderdns "$tmp" && chmod 0644 "$tmp" && mv -f -- "$tmp" "$HD_UPDATE_STATUS_FILE"; then
        :
    else
        rm -f -- "$tmp"
    fi
}
die() { printf '\n  Fout: %s\n' "$*" >&2; exit 1; }
as_service() { (cd / && runuser -u helderdns -- env -i PATH="$PATH" HOME="$DATA" "$BIN" "$@"); }
cleanup() {
    local rc=$?
    set +e
    if ((rc!=0 && SWITCH==1)); then
        update_progress rollback 90 'Nieuwe dienst niet gestart; vorige binary en service worden teruggezet.'
        printf '\n  Nieuwe dienst niet gestart. Controleer: journalctl -u helderdns -n 50\n' >&2
        systemctl stop helderdns.service >/dev/null 2>&1
        if [[ -s $BACKUP/old-bin && -s $BACKUP/old-unit ]]; then
            install -m 0755 "$BACKUP/old-bin" "$BIN"
            install -m 0644 "$BACKUP/old-unit" "$UNIT"
            if [[ -s $BACKUP/old-auth ]]; then install -o helderdns -g helderdns -m 0600 "$BACKUP/old-auth" "$DATA/beheer.json"; fi
            systemctl daemon-reload
            if ((RUNNING)); then systemctl start helderdns.service; fi
            say 'Oude binary en unit teruggezet. Controleer de dienst.'
        else
            printf '  Herstel zo nodig na installatie het wachtwoord met de stappen uit installatie.md.\n' >&2
        fi
    fi
    if [[ -n $BUILD && $BUILD == /var/tmp/hd-build.* ]]; then rm -rf -- "$BUILD"; fi
    if [[ -n $BACKUP && $BACKUP == /var/tmp/hd-stage.* ]]; then rm -rf -- "$BACKUP"; fi
}
main() {
    [[ $EUID == 0 && $(systemd-detect-virt --container 2>/dev/null || true) == lxc ]] || die 'Alleen uitvoeren als root in een LXC.'
    # shellcheck disable=SC1091
    . /etc/os-release
    [[ $ID == debian && $VERSION_ID == 13 ]] || die 'Debian 13 is vereist.'
    [[ -d /run/systemd/system ]] || die 'Geen systemd gevonden.'
    [[ ${HD_LAN:-} =~ ^[a-fA-F0-9:.,/]*$ && ${HD_ADMIN:-} =~ ^[a-fA-F0-9:.,/]*$ ]] || die 'Gebruik komma-gescheiden CIDR-netwerken, zonder spaties.'
    [[ -z ${HD_BLOCK_IP:-} || ${HD_BLOCK_IP} =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || die 'HD_BLOCK_IP moet een IPv4-adres zijn.'
    exec 8>/run/helderdns-setup.lock
    flock -n 8 || die 'Er loopt al een installatie in deze LXC.'
    trap cleanup EXIT
    update_progress dependencies 48 'Controleren en installeren van benodigde Debian-pakketten.'
    say 'Installeer de Debian-pakketten in de LXC.'
    apt-get -o Acquire::Retries=3 -o APT::Update::Error-Mode=any update || die 'apt-get update is mislukt. Controleer DNS, default route, firewall en tijd in de LXC.'
    apt-get -o Acquire::Retries=3 install -y --no-install-recommends \
        ca-certificates curl openssl iproute2 util-linux passwd golang-go gcc libc6-dev libsqlite3-dev pkg-config polkitd
    if systemctl is-active --quiet helderdns.service; then RUNNING=1; fi
    if ((RUNNING==0)); then
        local used
        used=$(ss -H -lntu '( sport = :53 or sport = :80 or sport = :8443 )')
        [[ -z $used ]] || die 'Poort 53, 80 of 8443 is al bezet. Gebruik een schone LXC. Geen andere dienst is uitgeschakeld.'
    fi
    if ! id helderdns >/dev/null 2>&1; then
        useradd --system --user-group --home-dir "$DATA" --no-create-home --shell /usr/sbin/nologin helderdns
    fi
    [[ $(id -u helderdns) != 0 && $(id -gn helderdns) == helderdns ]] || die 'Onverwachte bestaande gebruiker helderdns.'
    install -d -m 0700 -o helderdns -g helderdns "$DATA"
    install -d -m 0755 /usr/local/bin /etc/default
    BUILD=$(mktemp -d /var/tmp/hd-build.XXXXXXXX)
    BACKUP=$(mktemp -d /var/tmp/hd-stage.XXXXXXXX)
    if [[ ! ${HD_BUILD_COMMIT:-} =~ ^[0-9a-f]{40}$ ]]; then
        HD_BUILD_COMMIT=$(curl --proto '=https' --proto-redir '=https' -fsSL --connect-timeout 10 --max-time 20 \
            "https://api.github.com/repos/charlesderidder/helderdns/commits/${HD_REF:-main}" 2>/dev/null | grep -Eo '"sha"[[:space:]]*:[[:space:]]*"[0-9a-f]{40}"' | head -n1 | sed -E 's/.*"([0-9a-f]{40})"/\1/' || true)
    fi
    [[ ${HD_BUILD_COMMIT:-} =~ ^[0-9a-f]{40}$ ]] || HD_BUILD_COMMIT=unknown
    local ldflags="-s -w -X main.buildCommit=$HD_BUILD_COMMIT"
    update_progress compile 62 'Nieuwe binary compileren en Go-modules verifiëren.'
    say 'Compileer de vastgelegde Go-versies zonder rootrechten. Dit kan enkele minuten duren.'
    cp -R "$DIR"/go.mod "$DIR"/go.sum "$DIR"/*.go "$DIR"/web "$DIR"/extensie "$BUILD/"
    chown -R nobody:nogroup "$BUILD"
    # shellcheck disable=SC2016 # The inner shell deliberately expands LDFLAGS from env.
    (cd "$BUILD" && runuser -u nobody -- env -i HOME="$BUILD" PATH=/usr/bin:/bin GOTOOLCHAIN=local \
        GOPROXY=https://proxy.golang.org GOFLAGS=-modcacherw CGO_ENABLED=1 GOMAXPROCS=2 GOMEMLIMIT=750MiB \
        LDFLAGS="$ldflags" bash -ec 'go build -buildvcs=false -mod=readonly -trimpath -tags libsqlite3 -ldflags="$LDFLAGS" -o ./helderdns . && go mod verify')
    cmp -s "$DIR/go.sum" "$BUILD/go.sum" || die 'Go-controlebestand onverwacht veranderd.'
    if [[ ! -e $ENVFILE ]]; then
        {
            printf '# Reeksen in CIDR-notatie. Na een wijziging: systemctl restart helderdns\n'
            printf 'HD_LAN=%s\n' "${HD_LAN:-192.168.178.0/24}"
            if [[ -n ${HD_ADMIN:-} ]]; then printf 'HD_ADMIN=%s\n' "$HD_ADMIN"; else printf '# HD_ADMIN=192.168.178.0/24\n'; fi
            if [[ -n ${HD_BLOCK_IP:-} ]]; then printf 'HD_BLOCK_IP=%s\n' "$HD_BLOCK_IP"; fi
        } > "$ENVFILE"
    fi
    update_progress install 80 'Nieuwe binary en systemd-service installeren.'
    say 'Installeer de dienst, beheerlogin en het HTTPS-certificaat.'
    if [[ -s $BIN ]]; then cp -p "$BIN" "$BACKUP/old-bin"; fi
    if [[ -s $UNIT ]]; then cp -p "$UNIT" "$BACKUP/old-unit"; fi
    if [[ -s $DATA/beheer.json ]]; then cp -p "$DATA/beheer.json" "$BACKUP/old-auth"; fi
    if ((RUNNING)); then systemctl stop helderdns.service; fi
    SWITCH=1
    install -o root -g root -m 0755 "$BUILD/helderdns" "$BIN"
    install -o root -g root -m 0644 "$DIR/scripts/helderdns.service" "$UNIT"
    as_service init > "$BACKUP/first"
    systemctl daemon-reload
    update_progress restart 88 'HelderDNS-service herstarten en opstart controleren.'
    systemctl enable --now helderdns.service
    update_progress selftest 94 'DNS- en lokale zelftests uitvoeren.'
    local ok=0 address menu_alias=1
    for _ in {1..20}; do
        if as_service check > "$BACKUP/check" 2>&1; then ok=1; break; fi
        sleep 1
    done
    if ((ok==0)); then cat "$BACKUP/check" >&2; die 'De lokale zelftest is mislukt.'; fi
    SWITCH=0
	install -o root -g root -m 0755 "$DIR/scripts/helderdns-update" /usr/local/bin/helderdns-update
	install -d -m 0755 /etc/polkit-1/rules.d
	install -o root -g root -m 0644 "$DIR/scripts/49-helderdns-update.rules" /etc/polkit-1/rules.d/49-helderdns-update.rules
	install -o root -g root -m 0644 "$DIR/scripts/helderdns-update.service" /etc/systemd/system/helderdns-update.service
	systemctl daemon-reload
	install -o root -g root -m 0755 "$DIR/scripts/helderdns-menu-lxc" /usr/local/bin/helderdns-menu
    if [[ -e /usr/local/bin/update ]] && ! grep -Fq 'Interactive maintenance menu for HelderDNS' /usr/local/bin/update; then
        menu_alias=0
    elif command -v update >/dev/null && [[ $(command -v update) != /usr/local/bin/update ]]; then
        menu_alias=0
    fi
    if ((menu_alias)); then install -o root -g root -m 0755 "$DIR/scripts/helderdns-menu-lxc" /usr/local/bin/update; else say 'Er bestaat al een commando update; gebruik helderdns-menu om dit menu te openen.'; fi
    address=$(ip -o -4 addr show scope global | awk 'NR==1{split($4,a,"/");print a[1]}')
    say "Klaar: HelderDNS $(as_service version)"
    cat "$BACKUP/check"
    printf '\n  Dashboard: https://%s:8443/\n  DNS:       %s (UDP en TCP 53)\n' "${address:-<LXC-IP>}" "${address:-<LXC-IP>}"
    printf '  Vergelijk deze vingerafdruk met het certificaat in de browser:\n  '
    openssl x509 -noout -fingerprint -sha256 -in "$DATA/web.crt"
    if [[ -s $BACKUP/first ]]; then cat "$BACKUP/first"; else printf '\n  Je bestaande wachtwoord en gegevens zijn behouden.\n'; fi
    printf '  Onderhoudsmenu: voer update uit (of helderdns-menu bij een naamconflict).\n'
    printf '  Test eerst één apparaat. Daarna: MikroTik > IP > DHCP Server > Networks.\n  Zie installatie.md voor netwerk, privacy, updates en herstel.\n'
}
main "$@"
