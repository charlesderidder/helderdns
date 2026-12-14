# HelderDNS 1.7.4 — betrouwbare GitHub-updates en voortgang

> Deze lokale versie volgt op de bestaande GitHub-tag v1.7.3. De dashboardcontrole die daarbij is gemeld liet zien dat v1.7.3 naar commit `8a0d10fbba47` wees, terwijl `config.go` op die tag en op `main` versie 1.7.1 declareerde. Daarom gebruikt deze wijziging een nieuwe releaseversie in plaats van de bestaande tag stilzwijgend te verplaatsen. Publiceer de bijgewerkte broncode en maak de tag v1.7.4 op diezelfde commit om deze versie via HelderDNS-updates uit te rollen.

- De GitHub-controle leest nu ook de versie die `config.go` in de tag zelf declareert. Een tagnaam die niet overeenkomt met de bronversie wordt expliciet gemeld en niet als geldige release aangeboden.
- De updatehelper controleert de geselecteerde bronversie en commit, voorkomt een impliciete downgrade, en meldt wanneer GitHub `main` al exact dezelfde commit bevat. Een hernoemde tag alleen wordt niet meer als een nieuwe codeversie behandeld.
- De updater schrijft voortgangsfasen naar een statusbestand dat het dashboard kan lezen: bronselectie, validatie, download, archiefcontrole, installatie, compilatie, serviceherstart, zelftest, succes of fout.
- Het dashboard toont fase, voortgangsbalk, bron, tijdstip en fout-herstelhint. Het ververst de voortgang automatisch tijdens de update, ook na de korte serviceherstart.
- Het DNS-logboek probeert per domein het standaardicoon op `https://<host>/favicon.ico` te laden; het behoudt de lokale merk-/wereldbolfallback wanneer ophalen faalt. De browser verstuurt geen referrer, maar de faviconhost ziet het browser-IP. Door HelderDNS-DNS geblokkeerde hosts kunnen daarom geen externe favicon tonen.
- Bestaande backup- en rollbackprocedures blijven van kracht. Een fout wordt zichtbaar in het dashboard en de journaldetails blijven beschikbaar via `journalctl -u helderdns-update.service`.

Validatie voor deze wijziging: Go-tests, `go vet`, Go-race-tests, Go-build, JavaScript-syntaxchecks, shellsyntaxchecks, manifest-/configuratiecontroles en installer-tests. De volledige systemd-upgrade is in deze sandbox niet op een echte Debian-LXC uitgevoerd; voer na publicatie eerst een update op een test-LXC uit en controleer dat v1.7.4 daadwerkelijk op de gepubliceerde tag staat.
