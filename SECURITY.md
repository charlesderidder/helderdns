# Beveiligingsbeleid

HelderDNS is bedoeld voor gebruik op een vertrouwd LAN. Exposeer poort 8443 en DNS-poort 53 niet rechtstreeks naar het internet. Poort 80 (HTTP-blokkeerpagina) en, alleen wanneer de opt-in HTTPS-blokkeerpagina actief is, poort 443 mogen alleen vanaf beheerde LAN-clients bereikbaar zijn. Beperk dashboardtoegang via je firewall en `HD_ADMIN`. Bescherm backups; die kunnen DNS-historie, account-wachtwoordhashes, eventuele TOTP-geheime sleutels, de dashboard-private key en de optionele HTTPS-blokkeer-CA-private key bevatten. Deel de CA-sleutel nooit: clients die die CA vertrouwen accepteren certificaten die ermee zijn ondertekend.

## Een beveiligingsprobleem melden

Open een GitHub Security Advisory via de private meldingfunctie van de repository, zodra die functie beschikbaar is. Tot die tijd: maak een private melding aan de repository-eigenaar via het contactkanaal op diens GitHub-profiel. Plaats geen werkende exploit, IP-adressen, logs, wachtwoorden of persoonsgegevens in een openbare issue. Vermeld HelderDNS-versie, impact, reproduceerstappen en eventuele mitigatie. Deel geen echte gebruikers-DNS-logs.

We kunnen geen gegarandeerde reactietijd of bug-bounty beloven. Maak vóór updates een backup en controleer wijzigingen in het installatie-script voordat je het als root uitvoert. De dashboardknop voor bijwerken haalt een nieuwere stabiele GitHub-tag op, of forceert `main` als er geen nieuwere tag wordt herkend, en voert de installer met rootrechten uit. Gebruik die knop alleen als je de repository en de beheerder vertrouwt. De polkit-regel staat de servicegebruiker alleen toe om de vaste update-unit te starten; ze verleent geen algemene root-shell.

## Reikwijdte

- Beveiligingsproblemen in de dienst, API, authenticatie, updater, installer of browserextensie zijn relevant.
- Misbruik van een bewust ingevoerde openbare DNS-feed of een upstream-provider is niet automatisch een kwetsbaarheid van HelderDNS; meld wel onveilige URL-validatie of code-uitvoering.
- De dashboardwaarschuwing voor zelfondertekend HTTPS is geen publiek vertrouwd certificaat.
- Formulierwacht inspecteert uitsluitend lokale pagina-elementen voor risicowaarschuwingen. Het onderschept of verzamelt geen credentials.
