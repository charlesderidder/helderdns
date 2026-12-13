# Ontwerp: HTTPS-blokkeerpagina voor beheerde clients

**Status: code geïmplementeerd in HelderDNS 1.5.0.** Unit- en lokale TLS-roundtriptests slagen; installatie op een echte LXC en browservertrouwen na CA-installatie zijn nog niet op een gebruikersapparaat geverifieerd. Zie `installatie.md` voor bediening, trustwaarschuwingen en de algemene CA-installatiestappen.

## Waarom een HTTP-redirect niet volstaat

Bij `https://geblokkeerd.example` begint de browser met een TLS-handshake vóór hij een HTTP-verzoek kan sturen. De browser verwacht een geldig certificaat voor `geblokkeerd.example`. Een HTTP-server op poort 80 kan op dat moment geen redirect terugsturen. Een willekeurig of zelfondertekend certificaat op poort 443 veroorzaakt juist een certificaatwaarschuwing.

Daarom kan HelderDNS de pagina pas veilig over HTTPS tonen nadat de client expliciet een lokale HelderDNS-root-CA vertrouwt. De proxy maakt dan voor uitsluitend een momenteel geblokkeerde host een kortlevend certificaat dat door die CA is ondertekend. Dit is TLS-terminatie/onderschepping, ook al wordt de aanvraag niet naar de echte website doorgestuurd.

## Werking

1. De bestaande DNS-policy blijft geblokkeerde A-records naar het ingestelde lokale blokkeer-IP verwijzen.
2. Een **afzonderlijk, standaard uitgeschakeld** HTTPS-portaal luistert op TCP 443. Het schakelt alleen in als een beheerder dit expliciet activeert.
3. Tijdens TLS gebruikt de listener SNI en het bron-IP. Hij geeft alleen een hostcertificaat uit als het IP binnen `HD_LAN` valt en de actuele policy die host voor die client blokkeert.
4. Na de handshake controleert de HTTP-handler Host opnieuw tegen SNI en herhaalt hij de ACL- en blokkeercontrole. Een host die intussen is toegestaan krijgt geen portal en wordt niet als generieke proxy doorgestuurd.
5. Voor een geldige blokkade serveert HelderDNS de geconfigureerde HTML-pagina via HTTPS. De reden (waaronder de HaGeZi Fake-domeinenbron) blijft zichtbaar.
6. HelderDNS stuurt de aanvraag niet door naar de echte website, leest geen request-body/formulierwaarden en schrijft geen URL-pad of querystring naar een log. De portal toont standaard alleen de hostnaam om te voorkomen dat gevoelige URL-parameters worden weergegeven.

## Vertrouwen en installatie

- HelderDNS genereert een eigen root-CA en bewaart de private sleutel alleen lokaal, met beperkte bestandsrechten. De CA-certificaatdownload bevat **nooit** de private sleutel.
- De beheerder moet het certificaat handmatig en bewust installeren in de vertrouwde root-store van **ieder** beheerd apparaat, bijvoorbeeld met MDM/GPO of de platforminstructies. De SHA-256-vingerafdruk wordt in het dashboard getoond om de download apart te verifiëren. HelderDNS installeert of vertrouwt de CA niet stilzwijgend.
- Zonder die trust blijft de waarschuwing bestaan; de UI moet dat expliciet melden. Een wijziging/verlies van de CA vereist herinstallatie van de nieuwe trust op clients.
- De CA-private sleutel hoort niet in de portable configuratie-export. Bescherm hem met een volledige, vertrouwelijke LXC-backup. Als de CA-key uitlekt, kan die in theorie certificaten voor andere namen ondertekenen op clients die deze CA vertrouwen.

## Grenzen en risico's

- De CA geeft HelderDNS de technische mogelijkheid om TLS-certificaten voor hostnamen te maken. De voorgestelde code beperkt het gebruik tot hosts die DNS-filtering op dat moment blokkeert, maar clients vertrouwen de CA breder. Behandel de sleutel als zeer gevoelig.
- Apps met certificate pinning of een eigen trust-store kunnen verbinding weigeren. Sommige mobiele OS-versies vertrouwen door de gebruiker toegevoegde CA's niet automatisch voor alle apps.
- HSTS wordt pas compatibel nadat de CA correct als vertrouwd is geïnstalleerd. Dit is geen manier om de pagina te tonen aan clients waarop de CA ontbreekt.
- Clients die DoH/DoT, een VPN of een andere DNS-server gebruiken kunnen HelderDNS omzeilen.
- TCP 443 moet vanaf het LAN naar de LXC bereikbaar zijn. Als die poort al door een andere dienst wordt gebruikt, faalt het portaal veilig; de installer mag die dienst nooit uitschakelen. Het portaal moet niet vanaf WAN openstaan.
- De gebruiker moet vooraf geïnformeerd worden dat TLS-inspectie plaatsvindt. Geen wachtwoorden, formulierwaarden of HTTPS-inhoud mogen worden gelogd of opgeslagen.

## Verificatie en nog te testen

De implementatie bevat CA-generatie en strikte sleutelrechten, kortlevende hostcertificaten met begrensde cache en SNI-uitgifte, een opt-in TLS-listener, conflictcontrole voor TCP 443, ACL- en actuele-policycontroles, Host/SNI-validatie, een admin-only publieke CA-download en SHA-256-vingerafdruk. Er is een lokale zelftest via `helderdns check`.

Geautomatiseerde tests controleren CA-bestendigheid en bestandsrechten, certificaatvalidatie en domeinscope, alleen geblokkeerde LAN-hosts, ACL-afwijzing, Host/SNI-mismatch, geen reflectie van HTTPS-pad/query en een vertrouwde TLS-roundtrip naar status 451. De gehele lokale testsuite, race-tests, `go vet`, frontend/shell-syntax en gemockte installer-tests zijn uitgevoerd.

Nog niet geverifieerd: installatie op een echte Proxmox/LXC, CA-installatie op concrete OS/browser-versies en de daadwerkelijke waarschuwingvrije weergave op fysieke clients. Daarvoor zijn de exacte client-OS'en en browsers nodig. Apps met certificate pinning of afwijkende trust-stores kunnen blijven weigeren; de CA moet expliciet in de trust-store van elke beheerde client worden geïnstalleerd.
