# HelderDNS

**Een lokaal DNS-filter met een eenvoudig Nederlandstalig dashboard voor Proxmox LXC.** Open source · MIT · versie 1.8.1.

> HelderDNS is geen volledige internetproxy. Standaard filtert het DNS en kan het een pagina tonen bij gewone HTTP. Een expliciete HTTPS-blokkeeroptie termineert TLS alleen voor geblokkeerde hosts en vereist dat clients een HelderDNS-root-CA vertrouwen; de aanvraag wordt niet doorgestuurd. DNS-logs bevatten domeinnamen, geen pagina-inhoud of wachtwoorden. Een MikroTik die DNS doorstuurt kan als DNS-client zichtbaar zijn; zie [`installatie.md`](installatie.md) voor de privacy- en trustkeuzes.

[Lees de release notes](RELEASE-NOTES.md)

## Snel installeren

Publiceer eerst deze projectbestanden in de hoofdmap van `charlesderidder/helderdns` op GitHub. Controleer vervolgens de inhoud van `install.sh` en voer als root op de Proxmox VE amd64-node uit:

```bash
curl -fsSL https://raw.githubusercontent.com/charlesderidder/helderdns/main/install.sh | bash
```

De helper maakt een unprivileged Debian 13 LXC aan en installeert de dienst vanuit de publieke GitHub-broncode. Dashboard: `https://<LXC-IP>:8443/`. Het installatiescript toont het willekeurige eenmalige wachtwoord en de SHA-256-certificaatvingerafdruk. Maak het container-IP vast in DHCP. Werk een bestaande installatie met één opdracht bij: `helderdns-update` (uitvoeren als root binnen de LXC), of vanaf de Proxmox-node: `helderdns update`. Configuratie, wachtwoord en DNS-logboek blijven behouden. Nieuwe installaties gebruiken `192.168.178.0/24` als standaard LAN-toegangsnetwerk; pas `HD_LAN` en eventueel `HD_ADMIN` aan voor jouw subnetten. HelderDNS controleert bij het starten en daarna elk uur op nieuwere versies. Een groen bolletje bij **Updates** geeft aan dat er een nieuwe versie beschikbaar is. Daar vind je de versies en de voortgang van de installatie. De back-upstatus staat onderaan **Instellingen**. Een mislabeled tag of impliciete downgrade wordt niet als succesvolle update gepresenteerd; dezelfde main-commit wordt overgeslagen. De GitHub-updateknop blijft beschikbaar als automatische versieherkenning faalt. Maak vooraf een configuratieback-up; de update draait de GitHub-installer met rootrechten en kan de DNS-dienst kort onderbreken. Oudere installaties moeten de dashboard-updater eerst eenmalig binnenhalen via `helderdns-update`.

**Geen echte proxy:** een DNS-serverinstelling routeert niet alle internetpakketten door HelderDNS. DNS-rapporten gaan alleen over domeinnaamopvragingen. Alleen bij directe DHCP-uitgifte van het LXC-adres als DNS aan clients kan HelderDNS die client-IP's onderscheiden. Houd anders rekening met de MikroTik als zichtbare DNS-client.

Zie [`installatie.md`](installatie.md) voor volledige GitHub-publicatie, Proxmox, MikroTik, privacy, backups, update, herstel en probleemoplossing.

## Functies

- DNS over UDP en TCP op poort 53; upstream Quad9, Cloudflare, DNS-over-TLS of eigen IPv4-DNS-server.
- Algemeen en beveiligingsgerichte host-/domeinblokkeerlijsten, automatische updates, uitzonderingen en per-clientregels. Beleidsprofielen kunnen extra categoriebronnen op instelbare weekmomenten activeren, globaal of via gedeelde schema’s per apparaat-IP.
- Dashboard met statistieken, tijdreeksen, apparaten, domeinen, DNS-recordtypen, responscodes en exporteerbaar logboek; het DNS-logboek probeert favicons rechtstreeks op `https://<host>/favicon.ico` op te halen (de host ziet daardoor het browser-IP, er wordt geen referrer meegestuurd; geblokkeerde hosts kunnen bij het lokale fallback-icoon blijven).
- Lokale DNS-records, tijdelijke globale pauze, DNS-cache en configureerbare logretentie.
- Versleutelde, portable backup en herstel van de DNS-configuratie met een eigen wachtwoord; logs, accounts en TLS-certificaten vallen buiten dit configuratiebestand.
- Optionele HTTP-blokkeerpagina met opgeschoonde basis-HTML. Een afzonderlijke HTTPS-blokkeerpagina kan bewust worden ingeschakeld voor beheerde clients, maar vereist handmatige installatie van de HelderDNS-root-CA en termineert TLS uitsluitend voor geblokkeerde hosts.
- HTTPS-dashboard met meerdere accounts (beheerder of alleen-lezen), individuele wachtwoordhashes en optionele TOTP-2FA per gebruiker; rate limiting, sessies en CIDR-toegangsbeperking.
- Account- en tweestapsverificatiebeheer vanuit Instellingen. Root kan via de CLI een account herstellen; dat maakt een nieuw eenmalig wachtwoord en schakelt de 2FA van die account uit.
- Interactief terminalmenu met `update` in de HelderDNS-LXC en vanaf de Proxmox-node; bij een commando-conflict is `helderdns-menu` beschikbaar.
- Optionele browserextensie voor Chrome/Edge en Firefox: site blokkeren/toestaan via HelderDNS, pauzeren/hervatten en blokkeerlijsten verversen. Een apart beperkt en intrekbaar token geeft alleen toegang tot deze extensiehandelingen. Advertentie-elementen kunnen optioneel alleen per host in de huidige browser worden verborgen; dit is geen DNS- of netwerkbrede wijziging. Formulierwacht geeft lokaal waarschuwingen bij onveilige HTTP-/wachtwoordcombinaties en leest, verstuurt of bewaart **geen** veldinhoud, gebruikersnamen of wachtwoorden.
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

De demo luistert standaard alleen op `127.0.0.1:8080` en gebruikt fictieve data. Als je bewust de demo op je LAN bindt, gebruik geen privédata. De normale dienst gebruikt DNS UDP/TCP 53, HTTP-blokkade TCP 80 en het beheer-dashboard HTTPS 8443. De optionele HTTPS-blokkade gebruikt ook TCP 443. De installer configureert systemd met een niet-rootgebruiker en `CAP_NET_BIND_SERVICE`.

## Standaard databronnen en licenties

- StevenBlack Unified hosts, categorie algemeen: <https://github.com/StevenBlack/hosts> (bron en licentievoorwaarden van die upstream gelden).
- KADhosts, categorie Veiligheid: <https://github.com/PolishFiltersTeam/KADhosts> (CC BY-SA 4.0 zoals vermeld door de bron).
- Inter-variable: SIL Open Font License; Lucide: ISC; Simple Icons: CC0-project met merkspecifieke voorwaarden. Licentie- en merkbestanden zijn opgenomen in [`licenties/`](licenties/).
- Deze repository is MIT-licensed; zie [`LICENSE`](LICENSE). Derde-partijgegevens, fonts, pictogrammen en handelsmerken vallen niet automatisch onder de projectlicentie.

## Beveiliging en meldingen

HelderDNS is bedoeld voor vertrouwde LAN's. Stel het dashboard nooit onbeschermd open naar het internet; beperk firewall en `HD_ADMIN`. Raadpleeg [`SECURITY.md`](SECURITY.md) voor verantwoord melden. Beveiligingsmeldingen in de interface zijn DNS-filterhits, geen bewijs van bezoeken, loginpogingen of datalekken. De browseruitbreiding is optioneel en lokaal.
