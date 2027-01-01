# Release notes van HelderDNS

## v1.8.2 — Configuratieback-ups herstellen

- HelderDNS herkent het onbedoelde achtervoegsel van eerdere dashboarddownloads. Daardoor kun je bestaande back-ups met het oorspronkelijke back-upwachtwoord herstellen.
- Nieuwe downloads bevatten alleen de versleutelde back-up. De wachtwoordcontrole en integriteitscontrole blijven ongewijzigd.

## v1.8.1 — Bijwerken bij een GitHub-API-limiet

- De versiecontrole gebruikt nog één GitHub-API-aanvraag. Bij een limiet haalt HelderDNS de tags rechtstreeks via Git op.
- **Updates** toont wanneer de API weer gebruikt kan worden. Ook na een herstart wacht HelderDNS tot dat tijdstip met nieuwe API-aanvragen.
- De updatehelper werkt zonder GitHub-API, ook bij een opgegeven tag via `HD_REF`. Hij controleert de bronversie en downloadt het archief van dezelfde commit.

## v1.8.0 — Meerdere domeinen tegelijk blokkeren of toestaan

- Plak via **Domeinen blokkeren** of **Filterregels → Regel toevoegen** één HTTP- of HTTPS-URL per regel. Losse domeinen kun je ook scheiden met komma’s, puntkomma’s of spaties.
- De browser verwijdert paden en URL-parameters, slaat dubbele namen over en toont het aantal unieke domeinen. De regel geldt voor de hele hostnaam.
- De gekozen actie, het eventuele apparaat en de optie voor subdomeinen gelden voor de hele invoer. Een bestaande regel voor hetzelfde domein en apparaat wordt bijgewerkt.
- Bij ongeldige invoer zie je het regelnummer. HelderDNS slaat alle wijzigingen tegelijk op. Bij een fout of overschrijding van de grens van 5.000 handmatige regels blijven de bestaande regels ongewijzigd.

## v1.7.9 — Grotere blokkeerlijsten en afzonderlijk bijwerken

- De gezamenlijke limiet gaat van **1,2 miljoen naar 3 miljoen lijstregels**. Per bestand blijft de downloadlimiet 24 MiB.
- Bij het toevoegen van een actieve bron downloadt en verwerkt HelderDNS alleen de nieuwe lijst. De andere lijsten blijven in het geheugen beschikbaar.
- Bij een mislukte download of overschrijding van de limiet blijft de laatst bruikbare versie van de lijst actief. Met **Alleen deze lijst opnieuw laden** kun je de betreffende bron opnieuw proberen. De knop **Bijwerken** ververst alle actieve bronnen.
- Het dashboard telt een domein dat op meerdere actieve lijsten voorkomt één keer bij **Unieke domeinen**. Voor de gezamenlijke limiet telt het domein per lijst mee.

Kreeg je eerder bij DNSBunker CTI de melding over 1,2 miljoen lijstregels? Open na de update **Blokkeerlijsten** en klik bij die bron op **Alleen deze lijst opnieuw laden**.

## v1.7.8 — Slim blokkeren

Kies **Instellingen → DNS en filtering → Antwoord bij blokkade → Slim blokkeren** en sla op. Bij een upgrade blijft de bestaande antwoordmodus behouden.

- Algemene lijsten zoals StevenBlack · Unified blokkeren standaard stil met NXDOMAIN. Zo verwijzen geblokkeerde advertenties en trackers op deze lijsten niet meer naar je lokale netwerk.
- Handmatige blokkades, veiligheidslijsten en themalijsten blijven standaard de HelderDNS-blokkeerpagina tonen.
- Onder **Blokkeerlijsten** kies je per bron **Automatisch**, **Stil blokkeren** of **Blokkeerpagina**. De configuratieback-up bewaart deze keuzes.
- Stil geblokkeerde domeinen krijgen geen lokaal IP-adres of HTTPS-certificaat. Bij ingeschakelde logging blijven de blokkade en de reden zichtbaar in het DNS-logboek.

DNS maakt geen onderscheid tussen een direct bezoek en een ingesloten advertentie. Een stil geblokkeerd domein toont ook bij direct bezoek geen blokkeerpagina.

## v1.7.7 — Updates en back-ups

- Het nieuwe tabblad **Updates** toont de geïnstalleerde versie, de GitHub-versie en de voortgang van een installatie.
- HelderDNS controleert bij het starten en daarna elk uur op nieuwe versies. Bij een nieuwere versie verschijnt een groen bolletje naast **Updates**. Beweeg de muis over het menu-item om het versienummer te zien.
- Een andere Git-commit met hetzelfde versienummer geeft geen updatemelding meer.
- Het dashboard volgt de voortgang van de updatehelper tijdens de herstart. Een tijdelijke verbindingsonderbreking leidt niet meer tot een onterechte foutmelding. Opnieuw inloggen kan nodig zijn.
- De back-upstatus en de knoppen voor downloaden en herstellen staan onderaan **Instellingen**.

## v1.7.6 — Blokkeerpagina en lijstverwerking

- De schakelaar van een blokkeerlijst behoudt de gekozen stand tijdens het opslaan en automatisch verversen van het dashboard.
- Een nieuw ingeschakelde lijst krijgt voorrang na de lopende download. Andere lijsten worden hierdoor niet opnieuw gedownload. Per lijst zie je de wachtrijstatus, de domeinscan en het tijdstip van de laatste geslaagde scan.
- De HTTPS-blokkeerpagina start en stopt direct na het opslaan. Als poort 443 bezet is, blijven de vorige instellingen gelden.
- Het dashboard toont de HTTPS-status en legt uit waar het rootcertificaat in Windows hoort. Controleer de vingerafdruk voordat je de HelderDNS-CA vertrouwt op een beheerd apparaat.
- Bestaande e-maillinks op de blokkeerpagina vullen de website en de zichtbare blokkeerreden in. Bij een lijstblokkade krijgt de blacklist een eigen regel. Paden en URL-parameters blijven buiten het bericht.

## v1.7.5 — Proxmox-node-opdrachten

- De Proxmox-node krijgt een `helderdns`-helper die opdrachten veilig doorstuurt naar precies één LXC met de naam `helderdns`.
- Werk rechtstreeks vanaf de node bij met `helderdns update`; bij een oudere LXC zonder ingebouwde updater voert deze opdracht eenmalig de bestaande bootstrap-installatie uit.
- De CA-vingerafdruk is vanaf de node beschikbaar met `helderdns block-ca-fingerprint`; daardoor is `pct enter` niet meer nodig.
- Het bestaande `update`-commando blijft het interactieve onderhoudsmenu.

## v1.7.4 — betrouwbare GitHub-updates en voortgang

> Vanaf deze versie controleert HelderDNS of het versienummer uit de tag overeenkomt met de broncode.

- De GitHub-controle leest nu ook de versie die `config.go` in de tag zelf declareert. Een tagnaam die niet overeenkomt met de bronversie wordt expliciet gemeld en niet als geldige release aangeboden.
- De updatehelper controleert de geselecteerde bronversie en commit, voorkomt een impliciete downgrade, en meldt wanneer GitHub `main` al exact dezelfde commit bevat. Een hernoemde tag alleen wordt niet meer als een nieuwe codeversie behandeld.
- De updater schrijft voortgangsfasen naar een statusbestand dat het dashboard kan lezen: bronselectie, validatie, download, archiefcontrole, installatie, compilatie, serviceherstart, zelftest, succes of fout.
- Het dashboard toont fase, voortgangsbalk, bron, tijdstip en fout-herstelhint. Het ververst de voortgang automatisch tijdens de update, ook na de korte serviceherstart.
- Het DNS-logboek probeert per domein het standaardicoon op `https://<host>/favicon.ico` te laden; het behoudt de lokale merk-/wereldbolfallback wanneer ophalen faalt. De browser verstuurt geen referrer, maar de faviconhost ziet het browser-IP. Door HelderDNS-DNS geblokkeerde hosts kunnen daarom geen externe favicon tonen.
- Bestaande backup- en rollbackprocedures blijven van kracht. Een fout wordt zichtbaar in het dashboard en de journaldetails blijven beschikbaar via `journalctl -u helderdns-update.service`.

Validatie voor deze wijziging: Go-tests, `go vet`, Go-race-tests, Go-build, JavaScript-syntaxchecks, shellsyntaxchecks, manifest-/configuratiecontroles en installer-tests. De volledige systemd-upgrade is in deze sandbox niet op een echte Debian-LXC uitgevoerd; voer na publicatie eerst een update op een test-LXC uit en controleer dat v1.7.4 daadwerkelijk op de gepubliceerde tag staat.

## v1.7.3 en v1.7.2 — Tags van v1.7.1

Beide tags verwijzen naar dezelfde commit als v1.7.1 (`8a0d10fbba47`). De broncode vermeldt versie 1.7.1.

## v1.7.1 — GitHub-tags herkennen en gebruiken

- De controle zoekt nu expliciet de hoogste stabiele semver-tag (`vX.Y.Z`) op GitHub en vergelijkt die met de geïnstalleerde versie.
- Het dashboard toont zowel de tag en commit als de actuele GitHub-main-commit; onderscheidt een nieuwere tag van afwijkende main-code.
- De knop en terminal-updater installeren een nieuwere stabiele tag als die bestaat. Als geen nieuwere tag of geen herkenbare versie wordt gevonden, wordt `main` alsnog als geforceerde GitHub-update gebruikt.
- Het build-commit wordt in nieuwe builds opgeslagen, zodat gelijke versieteksten niet langer de enige controle zijn.

Een GitHub-tag maakt op zichzelf geen nieuwe versie-installatie: je moet de updateknop of terminal-updater uitvoeren. Als tag en `main` naar dezelfde commit verwijzen, leveren die twee bronnen dezelfde code op. De GitHub-tag `v1.7.0` op het moment van deze wijziging verwijst naar commit `7bb6e0489f7b`, dezelfde commit als `main`; de tagversie is ook 1.7.0. Een HelderDNS 1.7.0-installatie draait dus al die versie.

### Overige verbeteringen

- Lokale DNS-records hebben nu een numerieke IP-oplopende standaardsortering en kunnen ook op hostnaam of recordtype worden gesorteerd.
- Bij een herkende actuele versie meldt het dashboard expliciet dat de nieuwste versie al is geïnstalleerd; de GitHub-updateknop krijgt alleen nadruk als er een update beschikbaar is.
- Eén handmatige domeinregel geldt voor A-, AAAA- en HTTPS/SVCB-query's.
- De downloadbare browserextensie ondersteunt Chromium (Chrome/Edge) en Firefox. Ze biedt snelle domeinregels, pauzeren/hervatten en lijstverversing. Het optionele advertentie-elementfilter is lokaal per browser/host, niet een netwerkbrede DNS-wijziging.
- Extensietokens worden gehasht opgeslagen, eenmalig getoond, intrekbaar en beperkt tot de extensie-API (status, domeinregels, korte pauze en lijstverversing). Ze geven geen dashboard- of accountbeheer.

De Go-tests, vet/race-tests, JavaScript-syntaxchecks, manifest-JSON-controle, build en installer-tests zijn uitgevoerd. De extensie is niet in een echte Chrome-, Edge- of Firefox-installatie doorgeklikt; voor gebruik buiten tijdelijk/developer sideloading moeten de browserstores hun distributie-/ondertekeningsproces doorlopen.

## v1.7.0 — status, GitHub-update en herstel

### Systeemstatus op Overzicht

- Toont de geïnstalleerde versie en de status van GitHub-controle.
- Vergelijkt het vastgelegde build-commit (indien beschikbaar) en de versietekst uit de broncode op de vaste GitHub-branch `main`; toont commit-ID en datum.
- De knop **Nu via GitHub bijwerken** installeert de nieuwste broncode van `main`, ook als versieherkenning ontbreekt of geen update detecteert.
- De update draait de bestaande, gecontroleerde installer binnen dezelfde LXC; configuratie, accountgegevens, TLS-certificaat en DNS-logboek blijven buiten de gewijzigde binary behouden. De DNS-dienst kan kort herstarten.
- De servicegebruiker mag via een beperkte polkit-regel alleen de vaste `helderdns-update.service` starten.
- Toont de laatste generatie en het laatste herstel van de versleutelde configuratieback-up, plus herstelstappen.

De back-upstatus bewijst niet dat de browser het bestand heeft opgeslagen of dat de gebruiker het veilig buiten de LXC heeft bewaard. De export bevat geen accounts, DNS-logboek of TLS-certificaten. Voor volledig systeemherstel blijft een volledige Proxmox-LXC-back-up vereist.

### Verificatie

Go-tests, race-tests, `go vet`, JavaScript-/shell-syntaxiscontroles en de installercheck moeten vóór publicatie opnieuw worden uitgevoerd. Test de polkit-autorisatie en de update-run ook in een echte Debian 13 LXC; die containercontrole is niet te vervangen door de sandbox- of installer-mocks.

## v1.6.0 — beleidsprofielen en tijdschema’s

HelderDNS kan DNS-beleid nu laten wisselen op basis van dag en tijd. Daarmee kan een netwerk bijvoorbeeld overdag het standaardprofiel gebruiken en ’s nachts een strenger profiel met extra categorieblokkades.

### Wat is toegevoegd

- **Beleidsprofielen:** maak profielen met categorieën voor dreigingen, volwasseneninhoud, gokken, sociale netwerken en piraterij.
- **Tijdschema’s:** stel per weekdag maximaal vier tijdvakken in. Tijdvakken mogen over middernacht lopen; de klok volgt `Europe/Amsterdam` en houdt rekening met zomer- en wintertijd.
- **Netwerk- en apparaatbeleid:** kies een standaardschema voor het netwerk en wijs desgewenst een ander schema toe aan een apparaat.
- **Voorrang instelbaar:** configureer per profiel of expliciete toestemmingen profielblokkades mogen overstemmen. Handmatige blokkeerregels blijven leidend.
- **Selecteerbare bronnen:** categoriefeeds zijn afzonderlijk in te schakelen en te beheren. Bestaande algemene lijsten worden niet automatisch als een categorie beschouwd. Extra categorieblokkades staan standaard uit.
- **Back-ups:** profielen, schema’s en apparaatkoppelingen worden meegenomen in de back-up en hersteld.

### Veilig inschakelen

Controleer eerst de bronstatus van de feeds die je wilt gebruiken. Een categorie wordt door een schema geactiveerd wanneer het gekozen profiel die categorie blokkeert; feeds kunnen ook apart altijd actief worden gezet. Test het beleid met een klein aantal apparaten voordat je het als netwerkstandaard gebruikt.

### Verificatie

De Go-test-, race-test-, `go vet`-, JavaScript-syntaxis-, shell-syntaxis-, installer- en buildcontroles zijn geslaagd. De werking met echte LXC-containers en fysieke clientapparaten is nog niet gevalideerd.
