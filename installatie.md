# HelderDNS installeren en gebruiken

Deze handleiding hoort bij HelderDNS 1.3.0. De Proxmox-helper maakt automatisch een **Debian 13, unprivileged LXC** aan en installeert daarin de DNS-filterdienst, een HTTPS-dashboard en SQLite-logboek. Het project is bedoeld voor een eigen vertrouwd netwerk.

> **Belangrijke reikwijdte:** HelderDNS is een DNS-filter, geen HTTP(S)-proxy, VPN, firewall of pakketinspecteur. Een wijziging van DNS routeert niet al het internetverkeer door HelderDNS. HelderDNS kan alleen DNS-aanvragen zien die daadwerkelijk bij de LXC aankomen. Het registreert aangevraagde domeinnamen, geen bezochte URL's, pagina-inhoud, verbindingen, formulierwaarden of wachtwoorden. HTTPS beschermt de pagina-inhoud tegen meekijken; die inhoud wordt hier niet ontsleuteld.
>
> **MikroTik-keuze:** Als je alleen het DNS-serveradres in de MikroTik instelt en clients de router als DNS blijven gebruiken, ziet HelderDNS meestal de router als afzender. Wil je apparaten apart herkennen, laat dan de DHCP-server het LXC-IP rechtstreeks aan clients uitdelen (stap 7B). Kies daarvoor niet óók de router als alternatieve DNS-server.

## 1. Zet de repository op GitHub

1. Maak op GitHub de **openbare** repository `helderdns` aan onder je account `charlesderidder`.
2. Pak het HelderDNS-project uit en upload of push **de inhoud** van de projectmap naar de hoofdmap van de repository (`main`). De bestanden `install.sh`, `go.mod` en `scripts/` moeten dus direct op het hoogste niveau staan.
3. Controleer in de browser dat deze URL bestaat: <https://raw.githubusercontent.com/charlesderidder/helderdns/main/install.sh>.
4. Pas na het publiceren werkt de publieke installatieopdracht hieronder. De installatie haalt de projectbron op van GitHub en bouwt deze in de nieuwe LXC.

Als je Git lokaal gebruikt, kan dat bijvoorbeeld met:

```bash
git init
git add .
git commit -m "Eerste HelderDNS release"
git branch -M main
git remote add origin https://github.com/charlesderidder/helderdns.git
git push -u origin main
```

Als de repository al bestaat, gebruik je de bestaande Git-remote en push je naar `main`. Een `git push` kan alleen op een computer worden uitgevoerd waar GitHub-authenticatie is ingesteld.

## 2. Vooraf controleren

- Een ondersteunde, bijgewerkte **Proxmox VE-node op x86-64/amd64**, met roottoegang en internetverbinding. De helper zoekt een officieel Debian 13 amd64 LXC-template en downloadt dat zo nodig.
- Een bestaande opslag voor LXC-schijven met minstens circa 6 GiB vrij en template-opslag. Bij meerdere geschikte storages kiest de helper automatisch; je kunt ze expliciet kiezen (zie stap 3).
- Een netwerkbridge, standaard `vmbr0`, en een netwerk waarin de container via DHCP een vast te maken adres krijgt. Bepaal alvast een DHCP-reservering voor HelderDNS. De LXC moet buitenom een upstream DNS-server kunnen bereiken.
- UDP én TCP poort **53** en TCP poort **80** vrij in de LXC; HTTPS TCP poort **8443** bereikbaar vanaf je beheernetwerk. HelderDNS reserveert TCP 80 voor de optionele HTTP-blokkeerpagina; stel je firewall zo in dat die poort alleen vanaf je LAN bereikbaar is. Upstream DNS-over-TLS gebruikt uitgaand TCP 853; gewone upstream-DNS gebruikt UDP/TCP 53.
- De router/firewall laat DNS en beheer vanaf de bedoelde LAN-netwerken toe en blokkeert ze vanaf het internet. Stel de router eerst in met een **onafhankelijke bootstrap-DNS-server**; stuur de DNS van de LXC niet terug naar HelderDNS zelf.

De helper maakt een unprivileged container met `nesting=1,keyctl=1` (voor systemd in Debian 13), 2 cores, 1536 MiB RAM, 512 MiB swap, 6 GiB schijf, DHCP op `vmbr0`, autostart en een Debian 13-template. De bootstrap-DNS-server is standaard `9.9.9.9` (`HD_BOOT_DNS` aanpassen als jouw netwerk die niet rechtstreeks bereikbaar maakt). Een onvolledige `apt-get update` stopt met een fout in plaats van door te gaan met ontbrekende pakketindexen. Deze containernaam en versie kunnen niet door een tweede container met dezelfde naam op dezelfde node worden aangemaakt.

## 3. Installeren met één opdracht vanaf de Proxmox-node

Log in op **de Proxmox-shell als root** (niet op een gewone Linux-host, niet in de browserconsole van een andere container). Controleer desgewenst eerst de repository-URL uit stap 1. Voer daarna uit:

```bash
curl -fsSL https://raw.githubusercontent.com/charlesderidder/helderdns/main/install.sh | bash
```

Dit is een root-opdracht: controleer de inhoud van `install.sh` in je GitHub-repository voordat je hem uitvoert. De helper controleert de vereiste rootrechten, downloadt de broncode en maakt de container aan en installeert HelderDNS daarin. Hij schakelt geen bestaande netwerkdienst uit en overschrijft geen bestaande HelderDNS-CT. Bij een fout na het aanmaken blijft de CT beschikbaar om te herstellen; de installer toont het CT-nummer.

### Optionele netwerk- en storagekeuzes

Pas alleen aan wat nodig is. Gebruik `env` om waarden door te geven aan de shell die het script uitvoert; dit voorbeeld kiest bridge `vmbr1` en twee bestaande storages:

```bash
env HD_BRIDGE=vmbr1 HD_STORAGE=local-lvm HD_TEMPLATES=local \
  bash -c 'curl -fsSL https://raw.githubusercontent.com/charlesderidder/helderdns/main/install.sh | bash'
```

Beschikbare omgevingsvariabelen:

| Variabele | Standaard | Betekenis |
|---|---|---|
| `HD_CTID` | vrij CT-nummer | Gewenst vrij containernummer. |
| `HD_STORAGE` | automatisch | Bestaande actieve storage die `rootdir` ondersteunt. |
| `HD_TEMPLATES` | automatisch | Bestaande actieve storage voor `vztmpl`. |
| `HD_BRIDGE` | `vmbr0` | Bestaande Proxmox-netwerkbridge. |
| `HD_IP` | `dhcp` | DHCP of bijvoorbeeld `192.168.178.10/24`. |
| `HD_GW` | geen | Vereist bij statisch IPv4, bijvoorbeeld `192.168.178.1`; weggelaten bij DHCP. |
| `HD_VLAN` | geen | Optioneel VLAN-ID 1–4094. |
| `HD_BOOT_DNS` | `9.9.9.9` | Onafhankelijke IPv4-DNS voor de eerste installatie en container-bootstrap. |
| `HD_LAN` | `192.168.178.0/24` | CIDR-netwerken die de DNS-service mogen gebruiken. Pas dit aan voor extra subnetten of IPv6. |
| `HD_ADMIN` | gelijk aan `HD_LAN` | CIDR-netwerken die het beheer-dashboard mogen benaderen; pas dit apart aan om beheer te beperken. |
| `HD_BLOCK_IP` | automatisch gedetecteerd | Optioneel vast IPv4-adres van de LXC voor de HTTP-blokkeerpagina, alleen nodig bij meerdere netwerkinterfaces of als automatische keuze niet klopt. |
| `HD_REF` | `main` | GitHub-branch, tag of commitnaam voor een specifieke bronversie. |

Voorbeeld met statisch adres: vul een vrij adres in dat buiten de DHCP-pool valt, en je eigen gateway en bridge:

```bash
env HD_IP=192.168.178.10/24 HD_GW=192.168.178.1 HD_BRIDGE=vmbr0 \
  bash -c 'curl -fsSL https://raw.githubusercontent.com/charlesderidder/helderdns/main/install.sh | bash'
```

Plan een statisch containeradres **buiten** je DHCP-pool, of maak direct daarna een DHCP-reservering op de MikroTik. Een reservering is doorgaans eenvoudiger. Stel de DNS-server van de LXC niet in op zijn eigen IP. Gebruik alleen netwerken die je daadwerkelijk beheert; `HD_ADMIN` is de netwerktoegangsbeperking voor het dashboard, niet een extra gebruikersaccount.

## 4. Als de LXC al bestaat

De bovenstaande ene opdracht maakt op een Proxmox-node een nieuwe CT. Heb je zelf al een **Debian 13 LXC**, voer dezelfde opdracht dan als root uit **binnen die LXC**. De installatiescript herkent de LXC en installeert of werkt HelderDNS daar bij. Gebruik geen Debian-versie anders dan 13 voor deze ondersteunde route.

Om een checkout op de Proxmox-node lokaal te testen zonder de bron van GitHub op te halen, voer je vanuit de uitgepakte projectmap als root op de PVE-node uit:

```bash
bash ./install.sh --local
```

Dit maakt eveneens een nieuwe CT. Voor een update in een bestaande container ga je met `pct enter <CTID>` naar binnen en gebruik je daar de publieke opdracht uit stap 3, of haal je de gewenste checkout op en start je de installatie opnieuw binnen de LXC.

## 5. Eerste keer inloggen

Aan het einde meldt de installatie onder andere het dashboardadres, het DNS-adres, de SHA-256-certificaatvingerafdruk en de eerste gebruikersnaam (`beheerder`) met een **eenmalig, willekeurig wachtwoord**. Sla het wachtwoord meteen op in een wachtwoordmanager; het wordt niet nogmaals getoond. Bewaar ook de certificaatvingerafdruk.

1. Open vanaf je LAN `https://<LXC-IP>:8443/`, bijvoorbeeld `https://192.168.178.10:8443/`.
2. De eerste browsermelding is te verwachten: HelderDNS gebruikt een lokaal aangemaakt, zelfondertekend HTTPS-certificaat. Vergelijk de SHA-256-vingerafdruk die de browser bij de certificaatdetails toont met die uit de installatietekst **via een vertrouwd kanaal**. Accepteer pas daarna de uitzondering, of installeer het certificaat lokaal als vertrouwde CA. Er is geen openbaar domeincertificaat.
3. Log in als `beheerder` met het eenmalige wachtwoord. De sessie is beveiligd, 12 uur geldig en wordt met uitloggen ingetrokken. Verander het wachtwoord via **Instellingen → Aanmeldbeveiliging**.
4. Je kunt per account optioneel TOTP inschakelen met een authenticator-app (zoals Aegis, Google Authenticator of Microsoft Authenticator). Open **Instellingen → Aanmeldbeveiliging → Authenticator instellen**, bevestig met je wachtwoord en voeg de getoonde geheime sleutel handmatig toe in de app. Voer daarna de actuele 6-cijferige code in om te activeren. Bewaar de sleutel veilig; verlies je de authenticator, dan moet root de account herstellen via de CLI.
5. Een beheerder kan in **Instellingen → Gebruikersaccounts** gebruikers toevoegen, verwijderen en hun rol wijzigen. Een beheerder kan alles aanpassen. Een **alleen-lezen** account ziet dashboard en DNS-logboek, maar kan geen DNS-instellingen, filters of accounts wijzigen; het kan wel het eigen wachtwoord en 2FA beheren.
6. Bij een eerste installatie worden standaard de upstream **Quad9**, een algemene StevenBlack-hosts-lijst en de KADhosts-veiligheidslijst aangezet. De lijsten worden in de achtergrond bijgewerkt; een foutieve download vervangt de laatst geldige lijst niet.
7. Stel nog niets in op het hele netwerk: doe eerst de losse test in stap 6.

De bestanden staan onder `/var/lib/helderdns` en zijn alleen leesbaar voor de lokale servicegebruiker. Er zijn geen externe HelderDNS-accounts. Het accountbestand bevat de wachtwoordhashes en, wanneer actief, TOTP-geheime sleutels; bescherm backups streng.

## 6. Test eerst één apparaat

Op één computer of telefoon stel je tijdelijk het DNS-serveradres handmatig in op het HelderDNS-LXC-IP. Herlaad daarna een website en kijk onder **Overzicht**, **DNS-logboek** en **Apparaten**. Test ook dat domeinfiltering werkt door in **Regels** `blokkeer.helderdns.test` toe te voegen; haal de tijdelijke regel daarna weer weg. Het ingebouwde lokale testrecord is `controle.helderdns.test`.

Als je geen logregels ziet, controleer dan:

- dat het apparaat echt het LXC-adres als DNS gebruikt en geen VPN, Private DNS, Secure DNS/DoH, mobiele data of andere DNS-server;
- dat het LXC-IP bereikbaar is en UDP én TCP poort 53 niet worden gefilterd;
- dat DHCP-/netwerkconfiguratie geen ander DNS-adres meegeeft;
- of een domein of apparaat niet is gepauzeerd of uitgezonderd.

Android “Private DNS”, browsers met DNS-over-HTTPS, VPN-apps, Apple Private Relay en apps met eigen versleutelde DNS kunnen DNS-filtering omzeilen. HelderDNS onderschept die versleutelde verbindingen niet. Een DNS-verzoek is bovendien geen bewijs dat een website bewust geopend is: voorladen, advertenties, apps, updates en achtergrondprocessen doen ook aanvragen.

## 7. MikroTik configureren

**Reserveer het LXC-IP eerst** in IP → DHCP Server → Leases (maak de lease static), of configureer een statisch adres. Stel nooit een wisselend DHCP-adres op het hele netwerk in.

### 7A. Zoals gevraagd: alleen de DNS-server op de MikroTik wijzigen

In WinBox/WebFig ga je naar **IP → DNS**. Zet bij **Servers** het vaste HelderDNS-LXC-IP, bijvoorbeeld `192.168.178.10`, en schakel **Allow Remote Requests** in zodat LAN-clients DNS-vragen aan de router kunnen stellen. Houd de DHCP Network-optie **DNS Servers = MikroTik-router-IP** (bijvoorbeeld `192.168.178.1`) als clients via de router blijven vragen. De router stuurt die vragen door naar HelderDNS.

In RouterOS-terminal is de kerninstelling bijvoorbeeld:

```routeros
/ip dns set servers=192.168.178.10 allow-remote-requests=yes
```

Vervang het adres door het gereserveerde LXC-adres. Laat geen publiek DNS-adres als tweede fallback naast HelderDNS staan als je filtering verwacht; clients kunnen anders om de filter heen kiezen. Pas bestaande firewallregels verstandig aan zodat DNS-verkeer niet vanaf het internet toegankelijk is. Controleer **IP → Firewall → Filter Rules** en eventuele IPv6-regels: DNS-poort 53 mag bereikbaar zijn voor je LAN, niet voor WAN. Sta TCP-poort 80 alleen vanaf je LAN toe als je de configureerbare blokkeerpagina gebruikt; open die niet naar WAN.

**Gevolg voor apparaatstatistieken:** als de MikroTik de DNS-aanvraag doorstuurt, is de zichtbare client op HelderDNS doorgaans de MikroTik (of diens bronadres), niet het oorspronkelijke apparaat. Je kunt dan wel domeinen en aantallen zien die de router aan HelderDNS doorstuurt, maar doorgaans geen betrouwbare uitsplitsing per telefoon/laptop. Dat kan niet worden opgelost met alleen een dashboardinstelling.

### 7B. Optioneel: per apparaat zichtbaar maken

Wil je dat **Apparaten** individuele clients toont, laat je DHCP-server het gereserveerde LXC-IP rechtstreeks uitdelen als de enige DNS-server:

1. WinBox/WebFig: **IP → DHCP Server → Networks**, open het passende subnet en vul bij **DNS Servers** alleen het LXC-IP in (bijvoorbeeld `192.168.178.10`). Of pas het overeenkomstige netwerkprofiel aan in je RouterOS-configuratie.
2. Vernieuw DHCP-leases op testapparaten of verbreek en herstel hun netwerkverbinding. Controleer op het apparaat dat de DNS-server nu het LXC-IP is.
3. Configureer IPv6 afzonderlijk: als router advertisements/RDNSS een andere DNS-server aan IPv6-clients uitdelen, kan DNS via die server buiten HelderDNS om lopen. Deel het HelderDNS-adres ook via IPv6 uit zodra je een bereikbare, vaste IPv6 op de LXC hebt en die hebt toegestaan in `HD_LAN`; anders schakel het uitdelen van externe IPv6-DNS uit als dat voor jouw netwerk passend is.
4. Laat HelderDNS geen DNS-aanvragen terugsturen naar een DNS-server die weer terug naar HelderDNS wijst. Vermijd ook de MikroTik als alternatieve client-DNS als je per-client-IP's wilt behouden.

Gebruik je eigen RouterOS-versie, subnet, VLAN en firewallbeleid: controleer de gevolgen voordat je wijzigingen toepast. Maak desgewenst eerst een MikroTik-configuratiebackup. Bij twijfel: wijzig eerst één testsubnet of één testclient.

### 7C. Waarom “al het internetverkeer” niet door HelderDNS gaat

Een DNS-server vertaalt domeinnamen naar adressen. Nadat het antwoord is gegeven, maakt de client de verbinding zelf met de bestemming. HelderDNS is geen router in het datapad en ziet niet het volledige webadres (pad/query), de inhoud, alle verbindingen, uploads, wachtwoorden of bezochte pagina's. Daarvoor is een apart router/firewall-, VPN- of expliciet proxy-ontwerp nodig; dat is niet wat deze app implementeert. DNS-filtering op domeinnaam is de afbakening van HelderDNS.

## 8. Dashboard in het kort

- **Overzicht**: aantallen, tijdgrafiek, DNS-antwoorden, topdomeinen, apparaten en recente verzoeken.
- **DNS-logboek**: tijd, domein, IP/client, recordtype, blokkade/antwoord, filters en CSV-export. Niet een webgeschiedenis.
- **Apparaten** en **Domeinen**: DNS-statistieken en uitsplitsing; geef een IP-adres een eigen label. Apparaten worden ook passief in de huidige HelderDNS-sessie bijgehouden zodra hun DNS-verzoek de resolver bereikt. Beheerders kunnen vanuit **Apparaten** aanvullend een actieve scan starten. Die controleert maximaal 2048 privé-IPv4-adressen binnen `HD_LAN` met ICMP-ping en een TCP-verbinding op poort 53. De scan is beperkt, kan clients missen (bijvoorbeeld als ping wordt geblokkeerd) en resultaten blijven alleen in het geheugen tot HelderDNS herstart.
- **Regels**: een domein toestaan of blokkeren, globaal of voor een specifiek client-IP; subdomeinen vallen onder de regel.
- **Blokkeerlijsten**: voeg vertrouwde openbare HTTPS-hosts-/domeinlijsten toe, kies algemeen of veiligheid en schakel ze in of uit.
- **Veiligheid**: toont DNS-aanvragen die door ingeschakelde lijsten met categorie Veiligheid zijn geblokkeerd. Een aanvraag is **geen bewijs** van websitebezoek, phishing, accountinvoer of een datalek.
- **Onveilige formulieren**: optionele lokale Chrome/Edge-uitbreiding waarschuwt bij een wachtwoordveld op HTTP of een formulierbestemming op HTTP. Deze uitbreiding leest of bewaart **geen ingevulde namen, wachtwoorden of andere formuliervelden**, controleert geen indiening en bewijst geen datalek. Melding is een waarschuwing, geen bevestiging dat iemand iets heeft getypt. Zie `extensie/LEESMIJ.txt`.
- **Lokale DNS**: eigen hostnaam → LAN-IP.
- **Instellingen**: Quad9/Cloudflare/eigen DNS-upstream, optioneel DNS-over-TLS, cache en bewaartermijn. Nieuwe installaties gebruiken standaard `HelderDNS-blokkeerpagina · HTTP`. Kies deze optie bij **Antwoord bij blokkade** om geblokkeerde A-records naar de LXC te laten verwijzen. Pas de koptekst, het bericht en het tonen van de reden aan. De pagina vermeldt de HTTP-URL (host, pad en query) die bij de lokale webserver aankwam; die URL wordt niet aan het DNS-logboek toegevoegd. DNS-logboek uitzetten verwijdert ook historische statistieken; filtering blijft werken.

> **HTTP/HTTPS-beperking:** De configureerbare melding werkt bij gewone HTTP-aanvragen. HTTPS-sites gebruiken TLS en vaak HSTS; HelderDNS onderschept of ontsleutelt die verbindingen niet. Bij een geblokkeerde HTTPS-site toont de browser daarom doorgaans een eigen verbindingsfout, geen HelderDNS-pagina. De DNS-logboeken bevatten alleen domeinnamen, nooit HTTPS-paden of pagina-inhoud. Browsers met DoH/VPN kunnen de DNS-filtering omzeilen.

Begin met de standaardbewaartermijn van 7 dagen of kies een kortere termijn. Logregels bevatten domeinnaam, IP-adres, tijd en status. Houd er rekening mee dat logboeken in een thuisnetwerk gevoelige informatie kunnen onthullen. Download CSV of formulierwaarschuwingen alleen naar een beveiligde locatie en verwijder ze wanneer je ze niet meer nodig hebt.

## 9. Updates en beheer

Werk HelderDNS bij met één opdracht **in de bestaande LXC** (geen CT-verwijdering of heraanmaak):

```bash
helderdns-update
```

Deze opdracht wordt vanaf versie 1.1.0 geïnstalleerd. Werk je bij vanaf een oudere HelderDNS-versie waarop het commando nog ontbreekt, voer dan eenmalig de bestaande installatieroute uit in de LXC; die bewaart de gegevens en installeert ook de updater:

```bash
curl -fsSL https://raw.githubusercontent.com/charlesderidder/helderdns/main/install.sh | bash
```

Daarna volstaat `helderdns-update`. De updater haalt de nieuwste broncode van `main` op, bouwt en test de nieuwe dienst, en schakelt daarna de bestaande installatie over. Configuratie, wachtwoord, TLS-certificaat, instellingen en DNS-logboek in `/var/lib/helderdns` blijven behouden. Als build of zelftest faalt, probeert het installatieproces de vorige binary en systemd-unit terug te zetten. Voer geen tweede updater tegelijk uit. De Proxmox-node-shell kan de LXC openen met `pct enter <CTID>`.

Voor een specifieke gepubliceerde tag/branch kan eenmalig `HD_REF=v1.3.0 helderdns-update` worden gebruikt; kies alleen een versie die daadwerkelijk in GitHub is gepubliceerd. Standaard is `main`. Maak vooraf een Proxmox-back-up en lees de release notes bij grote versies.

### Interactief terminalmenu met `update`

Na een nieuwe installatie kun je als root `update` invoeren in de HelderDNS-LXC **of in de Proxmox-node-shell**. Het menu biedt bijwerken, accountnamen/2FA-status tonen, account herstellen (wachtwoord plus 2FA-reset), herstarten, status, zelftest en recente logs. De node-versie vindt de CT met de naam `helderdns`; het menu verwijdert of hermaakt de container niet. In de LXC is ook `helderdns-menu` beschikbaar.

Bij een bestaande LXC wordt het menu geïnstalleerd wanneer je die naar deze versie bijwerkt. De Proxmox-node krijgt het menu automatisch bij een nieuwe HelderDNS-installatie. Om alleen het menu op een node met een **bestaande** HelderDNS-CT te installeren, voer je eenmalig als root uit:

```bash
curl -fsSL https://raw.githubusercontent.com/charlesderidder/helderdns/main/install.sh | bash -s -- --install-menu
```

De installer laat een bestaand systeemcommando `update` ongemoeid; gebruik in dat geval `/usr/local/sbin/helderdns-menu` op de node of `helderdns-menu` in de LXC.

Handige beheeropdrachten:

```bash
systemctl status helderdns
journalctl -u helderdns -n 100 --no-pager
systemctl restart helderdns
systemctl stop helderdns
systemctl start helderdns
/usr/local/bin/helderdns check
```

HelderDNS draait als aparte niet-rootgebruiker `helderdns`. De systemd-service luistert op DNS UDP/TCP 53, HTTP-blokmeldingen TCP 80 en HTTPS-beheer TCP 8443. `helderdns check` controleert lokale DNS en de lokale HTTPS-beheer-API. Beheerluisteradres/-toegang wordt beperkt door `HD_ADMIN`; DNS-toegang door `HD_LAN`.

Om die netwerken aan te passen bewerk je `/etc/default/helderdns` in de LXC en herstart je de service. Voorbeeld:

```ini
HD_LAN=192.168.178.0/24,192.168.99.0/24,fc00::/7,fe80::/10
HD_ADMIN=192.168.178.0/24
```

Gebruik CIDR-notatie, geen spaties; na aanpassen:

```bash
systemctl restart helderdns
```

## 10. Wachtwoord, backup en herstel

- Bewaar de initiële uitvoer veilig en wijzig je eigen wachtwoord vanuit **Instellingen → Aanmeldbeveiliging**.
- Bij vergeten wachtwoord of verloren authenticator: voer als root in de LXC `helderdns reset-login <gebruikersnaam>` uit. De opdracht maakt een willekeurig, eenmalig wachtwoord, schakelt de 2FA van die gebruiker uit en herstart HelderDNS zodat sessies worden ingetrokken. Bewaar het getoonde wachtwoord veilig; stel na het aanmelden desgewenst opnieuw 2FA in.
- Je kunt hetzelfde vanaf de Proxmox-node uitvoeren, zonder eerst een shell in de LXC te openen: `pct exec <CTID> -- /usr/local/bin/helderdns reset-login <gebruikersnaam>`. Vervang `<CTID>` en de gebruikersnaam. De opdracht werkt binnen de bestaande container en verwijdert of hermaakt die niet.
- De oude opdracht `helderdns reset-password` blijft als snelkoppeling beschikbaar voor het account `beheerder`; voor elk ander account gebruik je `reset-login <gebruikersnaam>`.
- Maak bij een backup een consistente backup van de **hele LXC** of ten minste van `/var/lib/helderdns`, inclusief `config.json`, `beheer.json`, `web.crt`, `web.key` en `verzoeken.sqlite3`. Behandel deze backup als zeer vertrouwelijk: `beheer.json` bevat wachtwoordhashes en TOTP-sleutels, de TLS-private key en de database DNS-geschiedenis.
- Bij mislukte update controleer je `journalctl -u helderdns`. De installer probeert de vorige binary en systemd-unit terug te zetten. De configuratie en logs worden niet verwijderd. Controleer de service en herstel eventueel een eerdere containerbackup.
- Verwijder niet `/var/lib/helderdns` als je instellingen, wachtwoord en historie wilt behouden.

## 11. Problemen oplossen

| Probleem | Controle |
|---|---|
| Dashboard niet bereikbaar | DHCP-reservering en LXC-IP, TCP 8443, LAN/WAN-firewall, `systemctl status helderdns`, `journalctl -u helderdns`. Probeer `https://<IP>:8443/`. |
| Browser waarschuwt voor HTTPS | Verwacht bij het eerste zelfondertekende certificaat. Vergelijk de vingerafdruk; accepteer geen onbekend of gewijzigd certificaat blind. |
| Port 53 al bezet | Installer stopt zonder andere dienst uit te zetten. Controleer `ss -lntu` in de LXC; gebruik een schone Debian 13 LXC. |
| Geen verzoeken | Check DHCP/client DNS, VPN/DoH/Private DNS, IPv6-DNS, firewall op UDP **en** TCP 53 en client-IP in `HD_LAN`. |
| Alleen de MikroTik zichtbaar | De router stuurt DNS namens clients door; zet het LXC-adres rechtstreeks als DHCP-DNS op het clientsubnet (7B). |
| Namen blijven geblokkeerd na wijziging | Wis de HelderDNS-cache, hernieuw client-DNS-cache en wacht op eerder gecachte antwoorden buiten HelderDNS. |
| Lijst downloadt niet | Controleer uitgaand HTTPS/tijd op LXC en lijst-URL. De laatste geldige versie blijft actief. |
| Proxmox-helper stopt bij template/storage | Update Proxmox/template-index, controleer `pvesm status` en kies de juiste `HD_STORAGE`/`HD_TEMPLATES`; template moet Debian 13 amd64 zijn. |
| `apt-get update` meldt `Temporary failure resolving` | Controleer als eerste `namei -l /etc/resolv.conf` en leesbaarheid als `_apt`. In de CT hoort `/etc` minimaal `0755` te zijn. Oudere HelderDNS-helpers konden door de geërfde host-umask `077` bij `pct create` deze map onbedoeld op `0700` zetten; herstel in de CT met `chmod 0755 /etc`. Vergelijk daarna `nameserver`, `net0`, `ip route` en DNS-testen met een werkende LXC. |

## 12. Reikwijdte en veiligheid

HelderDNS geeft zicht op DNS-aanvragen en biedt DNS-gebaseerde domeinblokkades. Het kan geen credentials onderscheppen, geen HTTP(S)-sessies ontsleutelen en toont nooit gebruikersnamen of wachtwoorden. De Formulierwacht-extensie controleert lokaal alleen risicokenmerken van het hoofddocument; ze stuurt geen data naar de server. DNS via DoH/DoT/VPN, directe IP-adressen, mobiele verbindingen, een tweede DNS-server en andere versleutelde tunnels kunnen filtering omzeilen. Installeer nooit een TLS-interceptiecertificaat om HTTPS-inhoud heimelijk uit te lezen.

De actieve apparaatscan hierboven is geen DNS-lektest en bewijst niet dat een apparaat DNS omzeilt. In deze versie zijn geen externe DNS-lektests, DNS-spoofingdetectie, configureerbare webhooks of portable versleutelde HelderDNS-backup/herstel aanwezig. Een lijstcategorie ‘Veiligheid’ markeert alleen blokkades uit die ingeschakelde lijst; het is geen algemene malware- of reputatiecontrole. Gebruik voor herstel voorlopig een volledige Proxmox-LXC-backup of een consistente backup van `/var/lib/helderdns` zoals hieronder beschreven.

Dit is een eerste open-source release; ondanks offline tests is de automatische helper nog niet op een echte Proxmox-installatie uitgevoerd. Lees het script en maak vóór wijziging van een productienetwerk een Proxmox-backup. Rapporteer beveiligingsproblemen volgens `SECURITY.md`.
