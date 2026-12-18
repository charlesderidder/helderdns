# HelderDNS 1.7.5 — Proxmox-node-opdrachten

- De Proxmox-node krijgt een `helderdns`-helper die opdrachten veilig doorstuurt naar precies één LXC met de naam `helderdns`.
- Werk rechtstreeks vanaf de node bij met `helderdns update`; bij een oudere LXC zonder ingebouwde updater voert deze opdracht eenmalig de bestaande bootstrap-installatie uit.
- De CA-vingerafdruk is vanaf de node beschikbaar met `helderdns block-ca-fingerprint`; daardoor is `pct enter` niet meer nodig.
- Het bestaande `update`-commando blijft het interactieve onderhoudsmenu.

Publiceer deze commit als GitHub-tag `v1.7.5`, zodat de updater de bronversie en tagnaam als dezelfde release herkent.
