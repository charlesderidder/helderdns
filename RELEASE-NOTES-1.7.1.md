# HelderDNS 1.7.1 — GitHub-tags herkennen en gebruiken

- De controle zoekt nu expliciet de hoogste stabiele semver-tag (`vX.Y.Z`) op GitHub en vergelijkt die met de geïnstalleerde versie.
- Het dashboard toont zowel de tag en commit als de actuele GitHub-main-commit; onderscheidt een nieuwere tag van afwijkende main-code.
- De knop en terminal-updater installeren een nieuwere stabiele tag als die bestaat. Als geen nieuwere tag of geen herkenbare versie wordt gevonden, wordt `main` alsnog als geforceerde GitHub-update gebruikt.
- Het build-commit wordt in nieuwe builds opgeslagen, zodat gelijke versieteksten niet langer de enige controle zijn.

Een GitHub-tag maakt op zichzelf geen nieuwe versie-installatie: je moet de updateknop of terminal-updater uitvoeren. Als tag en `main` naar dezelfde commit verwijzen, leveren die twee bronnen dezelfde code op. De GitHub-tag `v1.7.0` op het moment van deze wijziging verwijst naar commit `7bb6e0489f7b`, dezelfde commit als `main`; de tagversie is ook 1.7.0. Een HelderDNS 1.7.0-installatie draait dus al die versie.
