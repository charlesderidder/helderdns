# Beveiligingsbeleid

HelderDNS is bedoeld voor gebruik op een vertrouwd LAN. Exposeer poort 8443 en DNS-poort 53 niet rechtstreeks naar het internet. Beperk dashboardtoegang via je firewall en `HD_ADMIN`. Bescherm backups; die bevatten DNS-historie, account-wachtwoordhashes, eventuele TOTP-geheime sleutels en de private HTTPS-sleutel.

## Een beveiligingsprobleem melden

Open een GitHub Security Advisory via de private meldingfunctie van de repository, zodra die functie beschikbaar is. Tot die tijd: maak een private melding aan de repository-eigenaar via het contactkanaal op diens GitHub-profiel. Plaats geen werkende exploit, IP-adressen, logs, wachtwoorden of persoonsgegevens in een openbare issue. Vermeld HelderDNS-versie, impact, reproduceerstappen en eventuele mitigatie. Deel geen echte gebruikers-DNS-logs.

We kunnen geen gegarandeerde reactietijd of bug-bounty beloven. Maak vóór updates een backup en controleer wijzigingen in het installatie-script voordat je het als root uitvoert.

## Reikwijdte

- Beveiligingsproblemen in de dienst, API, authenticatie, updater, installer of browserextensie zijn relevant.
- Misbruik van een bewust ingevoerde openbare DNS-feed of een upstream-provider is niet automatisch een kwetsbaarheid van HelderDNS; meld wel onveilige URL-validatie of code-uitvoering.
- De dashboardwaarschuwing voor zelfondertekend HTTPS is geen publiek vertrouwd certificaat.
- Formulierwacht inspecteert uitsluitend lokale pagina-elementen voor risicowaarschuwingen. Het onderschept of verzamelt geen credentials.
