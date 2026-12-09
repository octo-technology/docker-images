# Converged vs version décompilée

Comparaison point par point entre l'implémentation **converged** et la
version **décompilée** qui la précède. Le pendant vis-à-vis de la réécriture
se trouve dans [comparaison-version-reecrite.md](comparaison-version-reecrite.md).

|  | Version décompilée | Version converged |
|---|---|---|
| Branche / commit | `metrics-app` — `1ea23c5` (27/03/2026, Joseph Page) | `feat/metrics-app-converged` |
| Approche | reconstruction du comportement du binaire `arnaudmz/metrics-app:1.7` | contrat du binaire (hors `/trollolo`) sur un socle testé et intégré au dépôt |
| Contenu | `main.go` 206 l., `Dockerfile` 36 l., `go.mod`, `go.sum` | `main.go` 305 l., `main_test.go` 214 l. (7 tests), `Dockerfile` 42 l., `go.mod`, `go.sum`, `.dockerignore`, `.trivyignore.yaml`, `README.md`, workflow CI, 2 comparaisons |

## Routes

| Point | Décompilée | Converged | Statut |
|---|---|---|---|
| `GET /` | 200 — `Request from %s served by %s` | identique | conservé |
| `GET /healthz` | 200 — corps `OK` | identique, en silencieux dans les logs | conservé |
| `GET /sickz` | 500 — `Internal Server Error` | identique | conservé |
| `GET /version` | `{"commit_hash", "build_date"}` avec `build_date` en epoch | identique ; accepte en plus une date ISO 8601 (format des build-args de la CI), convertie en epoch | conservé |
| `GET /metrics` (GET uniquement) | exposition du registre par défaut | exposition d'un registre dédié au contenu équivalent | conservé |
| `GET/PUT/DELETE /trollolo/{key}` | routes Redis Sentinel (`REDIS_SENTINEL_ADDRS`, `REDIS_MASTER_NAME`) | supprimées | écarté (demande explicite : plus personne ne les utilise) |
| 404 / 405 du routeur | non instrumentés (absents des métriques) | comptés avec `handler="NotFound"` | léger sur-ensemble, cohérent avec les logs observés de l'original |

## Métriques

| Point | Décompilée | Converged | Statut |
|---|---|---|---|
| Noms et textes d'aide (`# HELP`) | `app_info`, `fake_load`, `http_requests_total`, `http_request_duration_seconds` | repris à l'identique | conservé |
| `app_info` | labels `{version, build_timestamp}` | identique | conservé |
| `fake_load` | 0–3, goroutine toutes les 5 s | identique ; goroutine annulable par contexte (arrêt propre) | conservé |
| Counter HTTP | `{code, handler, method}` | identique | conservé |
| Histogramme HTTP | `{handler}`, DefBuckets | identique | conservé |
| `go_*` / `process_*` | registre par défaut | collectors explicites sur registre dédié | conservé |
| `promhttp_*` (auto-instrumentation de `/metrics`) | via `promhttp.Handler()` | via `promhttp.InstrumentMetricHandler` | conservé |
| Instrumentation du code | 7 wrappers `instrument()` (un par route) | 1 middleware global | simplifié |

## Logs

| Point | Décompilée | Converged | Statut |
|---|---|---|---|
| Lignes d'accès JSON `API call` (`@marker`, `appname`, `duration_ns`, `handler`, `request_url`, …) | **absentes** | format exact observé de l'application d'origine | seule vraie lacune de la décompilée, corrigée (apport de la réécriture) |
| Exclusion de `/healthz` | sans objet | oui | ajouté |
| Logs applicatifs (`slog` JSON) | oui | identiques | conservé |

## Runtime

| Point | Décompilée | Converged | Statut |
|---|---|---|---|
| Timeout serveur | aucun | `ReadHeaderTimeout` 5 s | durci |
| Arrêt gracieux `SIGTERM` | non (`ListenAndServe` direct) | oui — `Shutdown` 5 s, `fake_load` arrêté par contexte | durci |
| Erreur `os.Hostname()` | dégradation en `unknown` | idem | conservé |
| Accès Redis | `context.Background()` sans timeout (risque de requête pendue) | dépendance supprimée | simplifié |

## Architecture du code

| Point | Décompilée | Converged | Statut |
|---|---|---|---|
| État global (`promauto`, `rdb`, `hostname`) | oui | tout injecté par `newApp` : handlers purs et testables | simplifié |
| Connaissance des routes | 8 `HandleFunc` en vrac | table de routes déclarative unique (mux + labels `handler` + logs + exclusion `/healthz`) : ajouter une route = 1 ligne | simplifié |
| Dépendances Go | `client_golang` v1.22.0 + `go-redis/v9` v9.7.3 | `client_golang` v1.25.0 (dernière) uniquement | modernisé, −1 dépendance |
| Directive `go` / image builder | `go 1.22` / `golang:1.24-alpine` | `go 1.26.0` / `golang:1.27-alpine` | aligné sur `download-api` et sur l'exigence de `client_golang` v1.25 |

## Dockerfile et CI

| Point | Décompilée | Converged | Statut |
|---|---|---|---|
| Labels OCI | présents **mais vides** : les `ARG` étaient déclarés dans le stage builder, invisibles dans le stage final | `ARG` globaux (avant le premier `FROM`) ré-exposés dans chaque stage : labels peuplés (`version=1.0.0`, `created=…`) | bug corrigé |
| Version applicative | toujours `dev` : aucun workflow, `VERSION` jamais fourni | `VERSION` passé par le workflow (`image-tag` ⇔ build-arg) : tag = `app_info` = `/version` = label OCI | corrigé |
| Utilisateur | root | `USER 1000` | durci |
| `-trimpath` | absent | présent | durci |
| Copie des sources | `COPY main.go .` — casse au premier fichier `.go` ajouté | `COPY . .` + `.dockerignore` (`.git`, `*_test.go`, `*.md`) | robuste |
| Multi-arch `amd64`/`arm64` | non testé (aucun CI) | via le workflow générique du dépôt (buildx/QEMU), comme les 4 autres images | intégré |
| Pipeline CI | **aucun** (image jamais construite, publiée ni scannée) | `test` (gofmt, vet, 7 tests) puis build/scan/trivy/lint/push du workflow générique | corrigé |
| Tests | aucun | 7 tests : routes, 404/405, exposition, `parseBuildDate`, logs, silence `/healthz`, plage `fake_load` | corrigé |
| Documentation | aucune | `README.md` + les 2 comparaisons | corrigé |
| `.trivyignore.yaml` | absent | commité `vulnerabilities: []` (convention des 4 autres images) | intégré |

## Bilan

La version converged conserve l'intégralité du contrat utile de la version
décompilée (routes, noms et labels de métriques, plages de valeurs, textes
d'aide, `promhttp_*`) et lui apporte ce qui lui manquait : access logs au
format observé, arrêt gracieux, timeouts, `USER 1000`, version réellement
injectée, pipeline CI complet, tests et documentation. Seules les routes
`/trollolo` (Redis) sont écartées — c'est le seul retrait fonctionnel, voulu.
