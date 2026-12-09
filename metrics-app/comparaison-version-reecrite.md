# Converged vs version réécrite « usage constaté »

Comparaison point par point entre l'implémentation **converged** et la
**réécriture** basée sur les seules fonctions constatées en usage, qui la
précède. Le pendant vis-à-vis de la version décompilée se trouve dans
[comparaison-version-decompilee.md](comparaison-version-decompilee.md).

|  | Version réécrite | Version converged |
|---|---|---|
| Branche / commit | `feat/metrics-app` — `3c80c2b` (08/12/2026, Yannig Perré) | `feat/metrics-app-converged` |
| Approche | réécrire uniquement ce qui est constaté en usage : `/`, `/healthz`, `/metrics` + access logs (README : « n'est pas une reconstruction de ses sources ») | compléter ce socle avec le contrat complet du binaire (hors `/trollolo`) |
| Contenu | `main.go` 152 l., `main_test.go` 131 l. (3 tests), `Dockerfile`, `.dockerignore`, `README.md` 33 l., `go.mod`, `go.sum`, workflow CI 47 l. | `main.go` 305 l., `main_test.go` 214 l. (7 tests), `Dockerfile` 42 l., `.dockerignore`, `.trivyignore.yaml`, `README.md`, workflow CI + les 2 comparaisons |

## Routes

| Point | Réécrite | Converged | Statut |
|---|---|---|---|
| `GET /` | 200, mais **toutes les méthodes acceptées** (`POST /` → 200) | 200, GET uniquement (405 sinon, header `Allow`) | conforme au binaire |
| `GET /healthz` | 200, corps vide | 200, corps `OK` | conforme au binaire |
| `GET /sickz` | absent | 500 — `Internal Server Error` | rétabli (utile aux TP alerting/sondes) |
| `GET /version` | absent | 200 — `{"commit_hash", "build_date"}` | rétabli |
| `GET /metrics` | toutes méthodes | GET uniquement | conforme au binaire |
| 404 | `http.NotFound` explicite, compté (`code="404"`) | 404 stdlib du mux, compté avec `handler="NotFound"` | enrichi |
| `/trollolo` | absent | absent | écarté (demande explicite) |

## Métriques

| Point | Réécrite | Converged | Statut |
|---|---|---|---|
| `app_info` | labels `{version}` | `{version, build_timestamp}` | conforme au binaire |
| `fake_load` | `GaugeFunc` 0–100, valeur re-tirée à chaque collecte (courbe en scie, seuils d'alerte à recalibrer) | 0–3 rafraîchie toutes les 5 s (comme le binaire) | restauré |
| Counter HTTP | `{code, method}` (via `promhttp.InstrumentHandlerCounter`, pas de label handler possible) | `{code, handler, method}` (middleware maison) | conforme au binaire |
| Histogramme HTTP | `{method}` | `{handler}` + DefBuckets | conforme au binaire |
| Comptage des 404/405 | oui | oui, avec le nom du handler | conservé, enrichi |
| Collectors Go/process | explicites sur registre dédié | identiques | conservé |
| `promhttp_*` (auto-instrumentation) | absents | restaurés via `InstrumentMetricHandler` | conforme au binaire |
| Comptage de `/metrics` lui-même | oui (documenté) | oui (documenté) | conservé |

## Logs

| Point | Réécrite | Converged | Statut |
|---|---|---|---|
| Ligne `API call` JSON (`@marker`, `appname`, `duration_ns`, `handler`, `request_url`, …) | format observé complet | identique — c'est l'apport majeur de la réécriture, conservé tel quel | conservé |
| Détermination du champ `handler` | `switch r.URL.Path` dupliquant la table de routage (dérive silencieuse possible) | dérivée de la table de routes déclarative | robuste |
| Exclusion `/healthz` | oui | oui (portée par la table, `quiet`) | conservé |
| Valeurs possibles de `handler` | `Default`, `Metrics`, `NotFound` | + `Sickz`, `Version` | enrichi |

## Runtime

| Point | Réécrite | Converged | Statut |
|---|---|---|---|
| Arrêt gracieux `SIGINT`/`SIGTERM` (`Shutdown` 5 s) | oui | identique | conservé |
| `ReadHeaderTimeout` | 5 s | identique | conservé |
| Erreur `os.Hostname()` | fatale — l'application refuse de démarrer | dégradation en `unknown` (choix du binaire : évite les crash-loops en TP) | ajusté |

## Packaging, versioning, CI

| Point | Réécrite | Converged | Statut |
|---|---|---|---|
| `USER 1000`, `-trimpath` | oui | identique | conservé |
| Source de la version | `ARG APP_VERSION=1.0.0` dans le Dockerfile, parsé par `awk` dans un job `get-version` | `image-tag` littéral dans le workflow (convention `download-api.yml`), passé en build-arg `VERSION` | aligné sur la convention du dépôt, job en moins |
| Sync version ⇔ tag | garantie par le `awk` | garantie par le build-arg (hunk du workflow générique, identique au commit `d8a2511` de `oci-labels`) | equivalent, plus simple |
| Labels OCI | absents | restaurés (convention `oci-labels`) | rétabli |
| `.dockerignore` | `.git`, `*_test.go` | + `*.md` | affiné |
| `.trivyignore.yaml` | absent (créé à la volée par le workflow) | commité `vulnerabilities: []` (convention des 4 autres images) | aligné |
| Multi-arch `amd64`/`arm64` | via le workflow générique (buildx/QEMU) | identique | conservé |
| Qualité Go en CI | `go test` seul | + `gofmt` (check) et `go vet` | durci |

## Tests

| Point | Réécrite | Converged | Statut |
|---|---|---|---|
| Endpoints + exposition + logs + silence `/healthz` | 3 tests | conservés et étendus : `/sickz`, `/version` (payload typé), 404, 405, `app_info` à 2 labels, `parseBuildDate` (epoch/ISO/invalide), plage de `fake_load` | étendu (3 → 7) |
| Portabilité | assertion `process_*` (Linux seulement) non gardée | gardée par `runtime.GOOS` | robuste |
| Style | stdlib `testing` uniquement | identique (aucune dépendance de test) | conservé |

## Dépendances

| Point | Réécrite | Converged | Statut |
|---|---|---|---|
| `prometheus/client_golang` | v1.25.0 | identique | conservé |
| Autres dépendances directes | aucune | aucune | conservé |
| `math/rand` (historique) | utilisé | `math/rand/v2` (modernité du binaire décompilé) | modernisé |

## Bilan

La réécriture a apporté le socle que la converged conserve presque
intégralement : architecture injectée et testable, access logs au format
observé, arrêt gracieux, `USER 1000`, `-trimpath`, CI et README. La converged
lui restitue la fidélité contractuelle évaporée : routes `/sickz` et
`/version`, 405 par patterns de routes, labels `handler` et
`build_timestamp`, `fake_load` 0–3 toutes les 5 s, `promhttp_*`, et
s'aligne sur les conventions du dépôt (`image-tag` littéral, labels OCI,
`.trivyignore.yaml`). Rien de fonctionnel de la réécrite n'est perdu : seul
le job `awk get-version` est remplacé par la convention du dépôt et la
GaugeFunc 0–100 de `fake_load` par le comportement du binaire.
