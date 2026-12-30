# HelderDNS installeren en gebruiken

Deze handleiding hoort bij HelderDNS 1.8.1. De Proxmox-helper maakt automatisch een **Debian 13, unprivileged LXC** aan en installeert daarin de DNS-filterdienst, een HTTPS-dashboard en SQLite-logboek. Het project is bedoeld voor een eigen vertrouwd netwerk.

> **Belangrijke reikwijdte:** HelderDNS is geen volledige HTTP(S)-proxy, VPN, firewall of pakketinspecteur. DNS routeert niet al het internetverkeer door HelderDNS. Standaard wordt HTTPS niet onderschept. Alleen als een beheerder de opt-in HTTPS-blokkeerpagina inschakelt en clients de HelderDNS-CA vertrouwen, wordt TLS voor uitsluitend geblokkeerde hosts lokaal beëindigd om de blokkadepagina te serveren; die aanvraag wordt niet naar de echte site doorgestuurd en formulierwaarden/request-bodies worden niet opgeslagen. DNS-logs bevatten aangevraagde domeinnamen, geen gewone URL-paden of pagina-inhoud.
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
- UDP én TCP poort **53**, TCP poort **80** en HTTPS TCP poort **8443** bereikbaar vanaf je beheernetwerk. TCP poort **443** moet ook vrij zijn als je de optionele HTTPS-blokkeerpagina inschakelt. HelderDNS reserveert poort 80 (en bij expliciete inschakeling poort 443); laat deze alleen vanaf je LAN bereikbaar zijn. Upstream DNS-over-TLS gebruikt uitgaand TCP 853; gewone upstream-DNS gebruikt UDP/TCP 53.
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
| `HD_BLOCK_IP` | automatisch gedetecteerd | Optioneel vast IPv4-adres van de LXC voor de HTTP- en HTTPS-blokkeerpagina, alleen nodig bij meerdere netwerkinterfaces of als automatische keuze niet klopt. |
| `HD_BLOCK_HTTPS` | `:443` | Bindadres voor het optionele HTTPS-blokkeerportaal; alleen gebruikt als **HTTPS-blokkeerpagina** expliciet is ingeschakeld. |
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
6. Nieuwe installaties krijgen standaard de upstream **Quad9**, de algemene StevenBlack-hosts-lijst, KADhosts en HaGeZi **Fake-domeinen**. Een bestaande configuratie zonder die bron voegt haar bij de volgende start toe, zolang de lijstlimiet niet al vol is. De bronnaam wordt in de blokkeerreden getoond, ook als het algemene vinkje voor redenweergave uit staat. De lijsten worden in de achtergrond bijgewerkt; een foutieve download vervangt de laatst geldige lijst niet.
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

### Blokkeren op iPhone en iPad zonder installatie

Kies in **Instellingen → Antwoord bij blokkade** voor **NXDOMAIN** als je op iPhone of iPad geen profiel of certificaat wilt installeren. HelderDNS blokkeert dan A, AAAA en HTTPS/SVCB voor de betreffende website, maar Safari toont zijn gewone melding dat de server niet bereikbaar is. Dat is het veilige en verwachte gedrag.

De optie **HelderDNS-blokkeerpagina HTTP** werkt alleen wanneer een site werkelijk via `http://` wordt geopend. Vrijwel alle websites gebruiken meteen HTTPS. Een eigen pagina bij HTTPS vereist TLS-terminatie met een HelderDNS-root-CA die op elk beheerd apparaat expliciet is vertrouwd; zonder die trust zou het systeem de HTTPS-beveiliging omzeilen. Gebruik die optie daarom alleen voor beheerde apparaten. Voor iPhone/iPad zonder installatie is een eigen blokkeerpagina technisch niet mogelijk en NXDOMAIN de aanbevolen keuze.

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
- **Filterregels** → **Regel toevoegen**. Plak één HTTP- of HTTPS-URL per regel. Losse domeinen mogen ook met komma’s, puntkomma’s of spaties ertussen. De browser haalt de hostnamen uit de URL’s en verwijdert dubbele namen. Zo wordt `https://www.voorbeeld.nl/nieuws` een regel voor `www.voorbeeld.nl`. Gebruik `voorbeeld.nl` met **Ook toepassen op subdomeinen** om het hele domein te blokkeren. De actie en het eventuele client-IP gelden voor alle namen. Een bestaande regel voor hetzelfde domein en apparaat wordt vervangen. Bij ongeldige invoer of overschrijding van de limiet van 5.000 handmatige regels wordt niets opgeslagen.
- **Profielen & schema’s**: combineer extra blocklistcategorieën in beleidsprofielen en activeer die op zelfgekozen weekdagen/tijden. Het gedeelde standaardschema geldt voor het netwerk; wijs een ander schema aan een apparaat toe of koppel hetzelfde schema aan meerdere apparaten. De beginconfiguratie bevat een uitgeschakeld voorbeeldschema met dagelijks 22:00–06:00 en een strenger nachtprofiel. Tijden zijn Europe/Amsterdam, inclusief zomer-/wintertijd. Per dag stel je één tijdvak in; een eindtijd vóór de start loopt door tot de volgende dag.
- **Blokkeerlijsten**: voeg vertrouwde openbare HTTPS-hosts-/domeinlijsten toe, kies type en categorie en bepaal of de bron altijd actief is of alleen via een profielcategorie. Vooraf ingestelde HaGeZi-bronnen voor dreigingsinformatie, volwassen inhoud, gokken, sociale netwerken en piraterij staan standaard uit; een bron wordt pas opgehaald/gebruikt als een actief profiel de categorie kiest. Bij toevoegen wordt alleen de nieuwe actieve bron opgehaald. Voor alle opgeslagen lijsten samen geldt een limiet van 3 miljoen lijstregels. Per download geldt maximaal 24 MiB. Bij een fout kun je **Alleen deze lijst opnieuw laden** kiezen. De knop **Bijwerken** ververst alle actieve bronnen.
- **Profielconflicten**: per profiel kies je of handmatige toestaanregels extra categorieblokkades mogen overrulen. Handmatige blokkeerregels blijven gelden; een apparaat dat expliciet is uitgezonderd blijft uitgezonderd. Een schema werkt op het bron-IP van DNS-aanvragen, niet op een bewezen apparaatidentiteit; gebruik vaste DHCP-reserveringen en laat clients rechtstreeks HelderDNS gebruiken voor betrouwbare toewijzing.
- **Veiligheid**: toont DNS-aanvragen die door ingeschakelde lijsten met categorie Veiligheid zijn geblokkeerd. Een aanvraag is **geen bewijs** van websitebezoek, phishing, accountinvoer of een datalek.
- **Onveilige formulieren**: optionele lokale Chrome/Edge-uitbreiding waarschuwt bij een wachtwoordveld op HTTP of een formulierbestemming op HTTP. Deze uitbreiding leest of bewaart **geen ingevulde namen, wachtwoorden of andere formuliervelden**, controleert geen indiening en bewijst geen datalek. Melding is een waarschuwing, geen bevestiging dat iemand iets heeft getypt. Zie `extensie/LEESMIJ.txt`.
- **Lokale DNS**: eigen hostnaam → LAN-IP.
- **Instellingen**: Quad9/Cloudflare/eigen DNS-upstream, optioneel DNS-over-TLS, cache en bewaartermijn. Nieuwe installaties gebruiken standaard `HelderDNS-blokkeerpagina`. Kies deze optie bij **Antwoord bij blokkade** om geblokkeerde A-records naar de LXC te laten verwijzen. Pas de koptekst, het bericht en het tonen van de reden aan. Het bericht ondersteunt platte tekst en een beperkte, opgeschoonde subset basis-HTML met inline stijlen (zoals kleur, lichte achtergrond, kader, afronding en padding); scripts, formulieren en externe inhoud worden verwijderd. De standaardweergave heeft een lichtgrijze achtergrond en rood kader. De pagina vermeldt de HTTP-URL (host, pad en query) die bij de lokale webserver aankwam; die URL wordt niet aan het DNS-logboek toegevoegd. DNS-logboek uitzetten verwijdert ook historische statistieken; filtering blijft werken.

### Slim blokkeren

Kies **Instellingen → DNS en filtering → Antwoord bij blokkade → Slim blokkeren** en sla op. Je bestaande HTTPS-instelling blijft behouden. Onder **Blokkeerlijsten** kun je per bron kiezen tussen **Automatisch**, **Stil blokkeren** en **Blokkeerpagina**. De keuze wordt direct opgeslagen en geldt alleen in de slimme modus.

- **Automatisch** blokkeert algemene lijsten zoals StevenBlack · Unified stil. Veiligheidslijsten en themalijsten zoals sociale netwerken en gokken gebruiken de blokkeerpagina.
- **Stil blokkeren** geeft NXDOMAIN terug. De browser krijgt geen lokaal IP-adres voor die blokkade. Dit voorkomt dat de verwijzing van bijvoorbeeld een advertentie naar HelderDNS een vraag om toegang tot het lokale netwerk veroorzaakt. Andere onderdelen van de website kunnen nog steeds om lokale toegang vragen.
- **Blokkeerpagina** gebruikt de ingestelde HTTP- en eventueel HTTPS-pagina. Een handmatige blokkeerregel heeft voorrang. Bij meerdere lijsten bepaalt de lijst die HelderDNS als reden toont het antwoord. Een veiligheidslijst krijgt normaal voorrang op een algemene lijst.

DNS maakt geen onderscheid tussen rechtstreeks bezoek en een ingesloten advertentie. Een stil geblokkeerd domein toont dus ook bij rechtstreeks bezoek geen blokkeerpagina. De blokkade en de reden blijven bij ingeschakelde logging in het DNS-logboek staan.

> **HTTPS-blokkeerpagina (opt-in, TLS-terminatie):** Standaard blijft HelderDNS DNS-only met alleen de HTTP-melding. Wil je voor geblokkeerde HTTPS-hosts ook de eigen pagina tonen, schakel dan in **Instellingen → DNS en filtering → HTTPS-blokkeerpagina** de optie voor TLS-inspectie bewust in. Bij opslaan start de HTTPS-blokkeerpagina direct. TCP 443 moet vrij en vanaf je LAN bereikbaar zijn. Is de poort bezet, dan blijven de vorige instellingen gelden.
>
> Bij inschakelen maakt HelderDNS een lokale root-CA. Download alleen het publieke certificaat vanuit Instellingen en vergelijk eerst de vingerafdruk met `helderdns block-ca-fingerprint`: in de LXC, of vanaf de Proxmox-node nadat de node-helper is geïnstalleerd. Installeer en vertrouw de CA daarna handmatig op **ieder beheerd clientapparaat**; HelderDNS doet dit niet automatisch. Zonder die stap blijft de browser een certificaatwaarschuwing tonen. Gebruik de systeemroot-store van Windows (Chrome/Edge), Systeem-sleutelhanger van macOS, profielinstallatie plus **Volledig vertrouwen** op iOS/iPadOS, CA-certificaatinstellingen op Android of de systeemtrust-store op Linux. Firefox kan een aparte trust-store gebruiken; controleer die browserinstelling ook.
>
> De HTTPS-listener geeft alleen voor een op dat moment geblokkeerde host een kortlevend certificaat uit en serveert lokaal de blokkeerpagina; hij proxy’t de aanvraag niet naar de echte site. De HTTPS-pagina toont standaard alleen de hostnaam: URL-pad, query en formulier-/request-body worden niet in de portal getoond of door HelderDNS opgeslagen. De CA is desondanks zeer gevoelig: een vertrouwde CA kan technisch certificaten voor andere hostnamen ondertekenen. Bescherm de private sleutel en LXC-backups, vertrouw deze CA niet op apparaten die je niet beheert en verwijder de CA handmatig uit clients wanneer je de functie definitief stopt. Apps met certificate pinning, eigen trust-stores of bepaalde ECH-instellingen kunnen niet werken met het portaal. DoH/VPN kan filtering omzeilen.

### CA installeren op Windows 10/11 (Chrome en Edge)

1. Gebruik alleen een beheerd testapparaat dat je zelf beheert. In HelderDNS sla je eerst de opt-ininstelling op en download je via een ingelogd beheeraccount `helderdns-block-ca.crt`. De download is alleen het publieke certificaat; de privésleutel blijft in de LXC.
2. Vergelijk de SHA-256-vingerafdruk van het DER-certificaat met `helderdns block-ca-fingerprint` in de LXC of vanaf de Proxmox-node. In PowerShell (pas het bestandspad aan) kun je de vingerafdruk berekenen zonder OpenSSL:

   ```powershell
   $pem = Get-Content "$env:USERPROFILE\Downloads\helderdns-block-ca.crt" -Raw
   $b64 = $pem -replace '-----BEGIN CERTIFICATE-----|-----END CERTIFICATE-----|\s', ''
   $der = [Convert]::FromBase64String($b64)
   $sha = [Security.Cryptography.SHA256]::Create()
   ($sha.ComputeHash($der) | ForEach-Object { $_.ToString('X2') }) -join ''
   ```

   De uitvoer moet exact overeenkomen met de hexadecimale SHA-256-waarde uit de LXC-opdracht (hoofdletters; zonder dubbele punten). Stop bij een afwijking.
3. Open `certmgr.msc` (Win+R) voor de **huidige Windows-gebruiker**. Ga naar **Trusted Root Certification Authorities → Certificates**, kies **All Tasks → Import**, selecteer het gedownloade `.crt`-bestand en plaats het expliciet in **Trusted Root Certification Authorities**. Controleer dat de certificaatnaam `HelderDNS HTTPS Block Page Root CA` is en accepteer de Windows-waarschuwing voor een root-CA alleen nadat de vingerafdruk onafhankelijk is gecontroleerd. Chrome en Edge gebruiken normaal de Windows-rootstore. Sluit en heropen de browser.
4. Maak in HelderDNS een tijdelijke blokkeerregel voor een test-host die je beheert, zorg dat **Antwoord bij blokkade** op de HelderDNS-portal staat, en open `https://<test-host>/` vanaf de toegestane LAN-client. Verwacht de lokale pagina zonder certificaatwaarschuwing. Verwijder daarna de tijdelijke regel.
5. Om de trust later in te trekken, open opnieuw `certmgr.msc`, zoek alleen het HelderDNS-certificaat dat bij deze installatie hoort onder **Trusted Root Certification Authorities → Certificates**, controleer de naam/vingerafdruk en verwijder het. In een organisatie met GPO/MDM gebruik je het beheerde certificaatbeleid; installeer deze CA nooit breder dan nodig.

Deze stappen zijn Windows-instructies; de browsertrust en de echte waarschuwingvrije weergave zijn nog niet op jouw apparaat geverifieerd. Firefox kan een eigen trust-instelling gebruiken. Gebruik op bedrijfsapparatuur de trust-store/MDM-procedure van je organisatie en laat de beheerder de vingerafdruk verifiëren.
Begin met de standaardbewaartermijn van 7 dagen of kies een kortere termijn. Logregels bevatten domeinnaam, IP-adres, tijd en status. Houd er rekening mee dat logboeken in een thuisnetwerk gevoelige informatie kunnen onthullen. Download CSV of formulierwaarschuwingen alleen naar een beveiligde locatie en verwijder ze wanneer je ze niet meer nodig hebt.

## 9. Updates en beheer

HelderDNS controleert bij het starten en daarna elk uur op nieuwe versies op GitHub, ook als het dashboard gesloten is. De installatie start alleen na een opdracht. Bij een hoger versienummer verschijnt een groen bolletje bij **Updates**. Beweeg de muis over het menu-item om het versienummer te zien. Een andere commit met hetzelfde versienummer geeft geen melding. Met **Controleer GitHub** vraag je direct een controle aan. HelderDNS vergelijkt de nieuwste stabiele tag met de bronversie en slaat onjuist gelabelde tags over. De updatehelper kiest alleen een versie-consistente tag of `main`, voorkomt impliciete downgrades en slaat een exacte commit-match over. De knop blijft beschikbaar om GitHub te controleren/bij te werken, ook als automatische versieherkenning niet lukt. Tijdens het proces toont **Updates** een voortgangsbalk en fase (bronselectie, validatie, download, bouwen/installeren, herstart en zelftest); de status blijft tijdens de korte serviceherstart bewaard. Bij een fout toont het dashboard een herstelhint; journaldetails staan in `journalctl -u helderdns-update.service`. De updater draait als root via de vaste systemd-helper, bewaart de configuratie en probeert bij mislukte zelftest de vorige binary en unit terug te zetten. Maak vooraf bij voorkeur een versleutelde configuratieback-up.

Onderaan **Instellingen** toont **Back-upstatus** wanneer een back-up is gegenereerd of een configuratie hersteld. Dit bewijst niet dat de browser het bestand succesvol heeft opgeslagen of dat je het buiten de LXC veilig hebt bewaard. Bewaar het `.helderdns-backup`-bestand en het zelfgekozen wachtwoord apart. Herstel de configuratie via **Instellingen → Back-upstatus → Configuratie herstellen**: selecteer het bestand, voer het wachtwoord in en bevestig het vervangen van de DNS-configuratie. Accounts, DNS-logboek en TLS-certificaten zitten niet in die configuratie-export. Voor volledig systeemherstel gebruik je een volledige Proxmox-LXC-back-up.

Werk HelderDNS bij met één opdracht **in de bestaande LXC** (geen CT-verwijdering of heraanmaak):

```bash
helderdns-update
```

Deze opdracht wordt vanaf versie 1.1.0 geïnstalleerd. Werk je bij vanaf een oudere HelderDNS-versie waarop het commando nog ontbreekt, voer dan eenmalig de bestaande installatieroute uit in de LXC; die bewaart de gegevens en installeert ook de updater:

```bash
curl -fsSL https://raw.githubusercontent.com/charlesderidder/helderdns/main/install.sh | bash
```

Daarna volstaat `helderdns-update`. De updater haalt bij een nieuwere stabiele `vX.Y.Z`-tag die tag op; anders gebruikt hij `main` als geforceerde GitHub-update. De updater bouwt en test de nieuwe dienst, en schakelt daarna de bestaande installatie over. Configuratie, wachtwoord, TLS-certificaat, instellingen en DNS-logboek in `/var/lib/helderdns` blijven behouden. Als build of zelftest faalt, probeert het installatieproces de vorige binary en systemd-unit terug te zetten. Voer geen tweede updater tegelijk uit. De Proxmox-node-shell kan de LXC openen met `pct enter <CTID>`.

Voor een specifieke gepubliceerde tag/branch kan eenmalig `HD_REF=v1.3.0 helderdns-update` worden gebruikt; kies alleen een versie die daadwerkelijk in GitHub is gepubliceerd. Standaard is `main`. Maak vooraf een Proxmox-back-up en lees de release notes bij grote versies.

### Interactief terminalmenu met `update`

Na een nieuwe installatie kun je als root `update` invoeren in de HelderDNS-LXC **of in de Proxmox-node-shell**. Het menu biedt bijwerken, accountnamen/2FA-status tonen, account herstellen (wachtwoord plus 2FA-reset), herstarten, status, zelftest en recente logs. De node-versie vindt de CT met de naam `helderdns`; het menu verwijdert of hermaakt de container niet. In de LXC is ook `helderdns-menu` beschikbaar.

Op de Proxmox-node werken ook directe opdrachten zonder eerst `pct enter` te gebruiken: `helderdns update`, `helderdns version`, `helderdns check`, `helderdns users` en `helderdns block-ca-fingerprint`. Deze node-helper kiest alleen automatisch wanneer er precies één LXC met de naam `helderdns` bestaat.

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
- **Alleen de DNS-configuratie meenemen/verplaatsen:** open **Instellingen → Back-upstatus → Versleutelde configuratieback-up**. Kies een uniek wachtwoord van minimaal 12 tekens, download het `.helderdns-backup`-bestand en bewaar het wachtwoord apart. Op de andere installatie kies je **Configuratie herstellen** en voer je het backupwachtwoord in. Dit omvat DNS-instellingen, handmatige regels, lokale records, apparaatprofielen, beleidsprofielen, tijdschema’s en blokkeerlijstconfiguratie. De blokkeellijsten zelf worden na herstel opnieuw gedownload. Gebruikersaccounts, DNS-historie, TLS-certificaten en de private HTTPS-blokkeer-CA-sleutel zijn bewust niet inbegrepen; de lokale accounts en certificaten blijven ongewijzigd. Bij herstel op een andere LXC moet je de CA van die LXC opnieuw op de clients installeren. De bestaande DNS-historie blijft staan, maar kan worden opgeschoond als de herstelde bewaartermijn korter is.
- Voor **volledig herstel van de hele server/LXC** maak je daarnaast een consistente Proxmox-backup van de LXC, of een offline/consistente kopie van `/var/lib/helderdns` met `config.json`, `beheer.json`, `web.crt`, `web.key`, de lijstbestanden en `verzoeken.sqlite3`; als HTTPS-blokkade aanstaat ook `blokkeer-ca.crt` en vooral de private sleutel `blokkeer-ca.key`. Behandel die kopie als zeer vertrouwelijk: `beheer.json` bevat wachtwoordhashes en TOTP-sleutels, de TLS-private keys en de database DNS-geschiedenis.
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

HelderDNS geeft zicht op DNS-aanvragen en biedt DNS-gebaseerde domeinblokkades. Het is geen credential-proxy en toont of bewaart nooit gebruikersnamen of wachtwoorden. Alleen bij de expliciet ingeschakelde HTTPS-blokkeerpagina wordt TLS voor een op dat moment geblokkeerde host lokaal beëindigd; het verkeer wordt niet doorgestuurd en inhoud/body wordt niet opgeslagen of als webverkeer geïnspecteerd. De Formulierwacht-extensie controleert lokaal alleen risicokenmerken van het hoofddocument; ze stuurt geen data naar de server. DNS via DoH/DoT/VPN, directe IP-adressen, mobiele verbindingen, een tweede DNS-server en andere versleutelde tunnels kunnen filtering omzeilen. Installeer nooit een TLS-interceptiecertificaat om HTTPS-inhoud heimelijk uit te lezen.

Zonder de opt-in HTTPS-blokkeerpagina én een vertrouwde CA op de client werkt de eigen portal alleen bij gewone HTTP op poort 80. Bij HTTPS kan Chrome dan waarschuwen: ‘Deze site biedt geen ondersteuning voor een beveiligde verbinding’ of `ERR_CONNECTION_REFUSED`; dat is geen fout in je HTML. Ook bij een HTTP-adres kan de browser eerst HTTPS proberen. Na inschakelen van het HTTPS-portaal, TCP 443-toegang vanaf het LAN en CA-installatie op de client hoort een geblokkeerde HTTPS-host de HelderDNS-pagina zonder certificaatwaarschuwing te tonen. Test eerst HTTP vanaf LAN met `curl -i --resolve blokkeer.helderdns.test:80:<LXC-IP> http://blokkeer.helderdns.test/`; test HTTPS pas nadat de CA op het testapparaat is vertrouwd.

De actieve apparaatscan hierboven is geen DNS-lektest en bewijst niet dat een apparaat DNS omzeilt. In deze versie zijn geen externe DNS-lektests, DNS-spoofingdetectie of configureerbare webhooks aanwezig. De versleutelde portable backup in **Instellingen → Beheer** bevat de DNS-configuratie, niet accounts, DNS-historie, certificaten of de gedownloade inhoud van blokkeerlijsten. Een lijstcategorie ‘Veiligheid’ markeert alleen blokkades uit die ingeschakelde lijst; het is geen algemene malware- of reputatiecontrole. Voor volledig systeemherstel (inclusief accounts, historie en certificaten) gebruik je een volledige Proxmox-LXC-backup of een consistente backup van `/var/lib/helderdns` zoals hierboven beschreven.

Dit is een eerste open-source release; ondanks offline tests is de automatische helper nog niet op een echte Proxmox-installatie uitgevoerd. Lees het script en maak vóór wijziging van een productienetwerk een Proxmox-backup. Rapporteer beveiligingsproblemen volgens `SECURITY.md`.
