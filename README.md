# HelderDNS

**Een lokaal DNS-filter met een eenvoudig Nederlandstalig dashboard voor Proxmox LXC.** Open source · MIT · versie 1.0.0.

> HelderDNS is geen internetproxy. Het filtert en logt uitsluitend DNS-aanvragen die de dienst bereiken. Het ziet geen bezochte pagina-inhoud, volledige URL's, HTTPS-verkeer of wachtwoorden. Een MikroTik die DNS doorstuurt kan als client zichtbaar zijn; zie [`installatie.md`](installatie.md) voor de twee netwerkkeuzes.

## Snel installeren

Publiceer eerst deze projectbestanden in de hoofdmap van `charlesderidder/helderdns` op GitHub. Controleer vervolgens de inhoud van `install.sh` en voer als root op de Proxmox VE amd64-node uit:

```bash
curl -fsSL https://raw.githubusercontent.com/charlesderidder/helderdns/main/install.sh | bash
```

De helper maakt een unprivileged Debian 13 LXC aan en installeert de dienst vanuit de publieke GitHub-broncode. Dashboard: `https://<LXC-IP>:8443/`. Het installatiescript toont het willekeurige eenmalige wachtwoord en de SHA-256-certificaatvingerafdruk. Maak het container-IP vast in DHCP. Een bestaande Debian 13 LXC kan worden geïnstalleerd of bijgewerkt door dezelfde opdracht **binnen de LXC** uit te voeren.

**Geen echte proxy:** een DNS-serverinstelling routeert niet alle internetpakketten door HelderDNS. DNS-rapporten gaan alleen over domeinnaamopvragingen. Alleen bij directe DHCP-uitgifte van het LXC-adres als DNS aan clients kan HelderDNS die client-IP's onderscheiden. Houd anders rekening met de MikroTik als zichtbare DNS-client.

Zie [`installatie.md`](installatie.md) voor volledige GitHub-publicatie, Proxmox, MikroTik, privacy, backups, update, herstel en probleemoplossing.

## Functies

- DNS over UDP en TCP op poort 53; upstream Quad9, Cloudflare, DNS-over-TLS of eigen IPv4-DNS-server.
- Algemeen en beveiligingsgerichte host-/domeinblokkeerlijsten, automatische updates, uitzonderingen en per-clientregels.
- Dashboard met statistieken, tijdreeksen, apparaten, domeinen, DNS-recordtypen, responscodes en exporteerbaar logboek.
- Lokale DNS-records, tijdelijke globale pauze, DNS-cache en configureerbare logretentie.
- HTTPS-dashboard, eenmalig gegenereerd beheerderswachtwoord, rate limiting, sessies en CIDR-toegangsbeperking.
- Optionele Chromium Formulierwacht: lokale waarschuwing over HTTP/wachtwoordveld of HTTP-formulierbestemming. **Leest, verstuurt of bewaart geen veldinhoud, gebruikersnamen of wachtwoorden.**
- Interactieve, volledig fictieve demo, zonder echte DNS, login of netwerkdownloads.

## Ontwikkelen en testen

Vereisten: Go 1.24+, CGO, GCC en SQLite-development headers (`libsqlite3-dev` op Debian). De SQLite-driver wordt statisch tegen de systeem-SQLite gebouwd via `-tags libsqlite3`.

```bash
go test -race -tags libsqlite3 ./...
go vet -tags libsqlite3 ./...
go build -tags libsqlite3 -o helderdns .
./helderdns demo
```

Optionele offline controle van het Proxmox-script (mockt de Proxmox-commando's; maakt niets aan):

```bash
bash tests/installer.sh
```

De demo luistert standaard alleen op `127.0.0.1:8080` en gebruikt fictieve data. Als je bewust de demo op je LAN bindt, gebruik geen privédata. De normale dienst vereist root/capability voor poort 53; de installer configureert systemd met een niet-rootgebruiker en `CAP_NET_BIND_SERVICE`.

## Standaard databronnen en licenties

- StevenBlack Unified hosts, categorie algemeen: <https://github.com/StevenBlack/hosts> (bron en licentievoorwaarden van die upstream gelden).
- KADhosts, categorie Veiligheid: <https://github.com/PolishFiltersTeam/KADhosts> (CC BY-SA 4.0 zoals vermeld door de bron).
- Inter-variable: SIL Open Font License; Lucide: ISC; Simple Icons: CC0-project met merkspecifieke voorwaarden. Licentie- en merkbestanden zijn opgenomen in [`licenties/`](licenties/).
- Deze repository is MIT-licensed; zie [`LICENSE`](LICENSE). Derde-partijgegevens, fonts, pictogrammen en handelsmerken vallen niet automatisch onder de projectlicentie.

## Beveiliging en meldingen

HelderDNS is bedoeld voor vertrouwde LAN's. Stel het dashboard nooit onbeschermd open naar het internet; beperk firewall en `HD_ADMIN`. Raadpleeg [`SECURITY.md`](SECURITY.md) voor verantwoord melden. Beveiligingsmeldingen in de interface zijn DNS-filterhits, geen bewijs van bezoeken, loginpogingen of datalekken. De browseruitbreiding is optioneel en lokaal.
