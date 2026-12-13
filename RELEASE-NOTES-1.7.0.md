# HelderDNS 1.7.0 — status, GitHub-update en herstel

## Systeemstatus op Overzicht

- Toont de geïnstalleerde versie en de status van GitHub-controle.
- Vergelijkt het vastgelegde build-commit (indien beschikbaar) en de versietekst uit de broncode op de vaste GitHub-branch `main`; toont commit-ID en datum.
- De knop **Nu via GitHub bijwerken** installeert de nieuwste broncode van `main`, ook als versieherkenning ontbreekt of geen update detecteert.
- De update draait de bestaande, gecontroleerde installer binnen dezelfde LXC; configuratie, accountgegevens, TLS-certificaat en DNS-logboek blijven buiten de gewijzigde binary behouden. De DNS-dienst kan kort herstarten.
- De servicegebruiker mag via een beperkte polkit-regel alleen de vaste `helderdns-update.service` starten.
- Toont de laatste generatie en het laatste herstel van de versleutelde configuratieback-up, plus herstelstappen.

De back-upstatus bewijst niet dat de browser het bestand heeft opgeslagen of dat de gebruiker het veilig buiten de LXC heeft bewaard. De export bevat geen accounts, DNS-logboek of TLS-certificaten. Voor volledig systeemherstel blijft een volledige Proxmox-LXC-back-up vereist.

## Verificatie

Go-tests, race-tests, `go vet`, JavaScript-/shell-syntaxiscontroles en de installercheck moeten vóór publicatie opnieuw worden uitgevoerd. Test de polkit-autorisatie en de update-run ook in een echte Debian 13 LXC; die containercontrole is niet te vervangen door de sandbox- of installer-mocks.
