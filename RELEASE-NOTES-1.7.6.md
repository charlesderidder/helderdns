# HelderDNS 1.7.6 — Blokkeerpagina en lijstverwerking

- De schakelaar van een blokkeerlijst behoudt de gekozen stand tijdens het opslaan en automatisch verversen van het dashboard.
- Een nieuw ingeschakelde lijst krijgt voorrang na de lopende download. Andere lijsten worden hierdoor niet opnieuw gedownload. Per lijst zie je de wachtrijstatus, de domeinscan en het tijdstip van de laatste geslaagde scan.
- De HTTPS-blokkeerpagina start en stopt direct na het opslaan. Als poort 443 bezet is, blijven de vorige instellingen gelden.
- Het dashboard toont de HTTPS-status en legt uit waar het rootcertificaat in Windows hoort. Controleer de vingerafdruk voordat je de HelderDNS-CA vertrouwt op een beheerd apparaat.
- Bestaande e-maillinks op de blokkeerpagina vullen de website en de zichtbare blokkeerreden in. Bij een lijstblokkade krijgt de blacklist een eigen regel. Paden en URL-parameters blijven buiten het bericht.
