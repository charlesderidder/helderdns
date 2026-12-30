# HelderDNS 1.7.8 — Slim blokkeren

Kies **Instellingen → DNS en filtering → Antwoord bij blokkade → Slim blokkeren** en sla op. Bij een upgrade blijft de bestaande antwoordmodus behouden.

- Algemene lijsten zoals StevenBlack · Unified blokkeren standaard stil met NXDOMAIN. Zo verwijzen geblokkeerde advertenties en trackers op deze lijsten niet meer naar je lokale netwerk.
- Handmatige blokkades, veiligheidslijsten en themalijsten blijven standaard de HelderDNS-blokkeerpagina tonen.
- Onder **Blokkeerlijsten** kies je per bron **Automatisch**, **Stil blokkeren** of **Blokkeerpagina**. De configuratieback-up bewaart deze keuzes.
- Stil geblokkeerde domeinen krijgen geen lokaal IP-adres of HTTPS-certificaat. Bij ingeschakelde logging blijven de blokkade en de reden zichtbaar in het DNS-logboek.

DNS maakt geen onderscheid tussen een direct bezoek en een ingesloten advertentie. Een stil geblokkeerd domein toont ook bij direct bezoek geen blokkeerpagina.
