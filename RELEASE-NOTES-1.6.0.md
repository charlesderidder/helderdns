# HelderDNS 1.6.0 — beleidsprofielen en tijdschema’s

HelderDNS kan DNS-beleid nu laten wisselen op basis van dag en tijd. Daarmee kan een netwerk bijvoorbeeld overdag het standaardprofiel gebruiken en ’s nachts een strenger profiel met extra categorieblokkades.

## Wat is toegevoegd

- **Beleidsprofielen:** maak profielen met categorieën voor dreigingen, volwasseneninhoud, gokken, sociale netwerken en piraterij.
- **Tijdschema’s:** stel per weekdag maximaal vier tijdvakken in. Tijdvakken mogen over middernacht lopen; de klok volgt `Europe/Amsterdam` en houdt rekening met zomer- en wintertijd.
- **Netwerk- en apparaatbeleid:** kies een standaardschema voor het netwerk en wijs desgewenst een ander schema toe aan een apparaat.
- **Voorrang instelbaar:** configureer per profiel of expliciete toestemmingen profielblokkades mogen overstemmen. Handmatige blokkeerregels blijven leidend.
- **Selecteerbare bronnen:** categoriefeeds zijn afzonderlijk in te schakelen en te beheren. Bestaande algemene lijsten worden niet automatisch als een categorie beschouwd. Extra categorieblokkades staan standaard uit.
- **Back-ups:** profielen, schema’s en apparaatkoppelingen worden meegenomen in de back-up en hersteld.

## Veilig inschakelen

Controleer eerst de bronstatus van de feeds die je wilt gebruiken. Een categorie wordt door een schema geactiveerd wanneer het gekozen profiel die categorie blokkeert; feeds kunnen ook apart altijd actief worden gezet. Test het beleid met een klein aantal apparaten voordat je het als netwerkstandaard gebruikt.

## Verificatie

De Go-test-, race-test-, `go vet`-, JavaScript-syntaxis-, shell-syntaxis-, installer- en buildcontroles zijn geslaagd. De werking met echte LXC-containers en fysieke clientapparaten is nog niet gevalideerd.
