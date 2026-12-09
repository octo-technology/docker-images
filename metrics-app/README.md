# Metrics app

Application autonome de démonstration pour les TP de supervision (métriques
Prometheus, Grafana, logs). Elle remplace l'image `arnaudmz/metrics-app:1.7`,
dont elle reprend le contrat observable : routes, noms et labels de
métriques, format des logs. Les routes `/trollolo` (adossées à Redis) n'ont
pas été reprises.

```sh
docker build -t metrics-app:1.0.0 metrics-app
docker run --rm -p 8080:8080 metrics-app:1.0.0
```

## Routes

Le serveur écoute sur le port 8080 :

| Méthode | Route | Réponse |
|---|---|---|
| `GET` | `/` | 200 — `Request from <client> served by <hostname>` |
| `GET` | `/healthz` | 200 — corps `OK` (health check, silencieux dans les logs) |
| `GET` | `/sickz` | 500 — simule une application défaillante pour valider l'alerting |
| `GET` | `/version` | 200 — `{"commit_hash": "<version>", "build_date": <epoch unix, 0 si inconnu>}` |
| `GET` | `/metrics` | exposition Prometheus |
| autres | — | 404 (`NotFound`) ou 405 (mauvaise méthode HTTP) |

## Métriques

- `app_info{version, build_timestamp} = 1` — version et horodatage du commit
  construit (epoch Unix en CI, `unknown` en build local).
- `fake_load` — charge simulée : nouvelle valeur aléatoire entre 0 et 3
  toutes les 5 secondes.
- `http_requests_total{code, handler, method}` et
  `http_request_duration_seconds{handler}` — toutes les requêtes, avec le nom
  du handler : `Default`, `Healthz`, `Sickz`, `Version`, `Metrics`, ou
  `NotFound` pour les requêtes qui ne correspondent à aucune route (404, 405,
  redirections du routeur). Le label `method` est en minuscules ; les
  méthodes HTTP non standard sont regroupées sous `other`.
- Collectors standards Go et process (`go_*`, `process_*`) et
  auto-instrumentation de `/metrics` (`promhttp_*`).

Les requêtes, y compris vers `/metrics`, sont comptabilisées après leur
traitement : une collecte apparaît donc dans la collecte suivante.

## Logs

Chaque requête, sauf `GET /healthz`, produit sur la sortie standard une ligne
JSON `API call` avec notamment : `date` (RFC 3339 UTC), `level`, `message`,
`@marker ["sourcecode","golang"]`, `appname "/app"`, `duration_ns`,
`handler`, `hostname`, `method`, `remote_addr`, `request_url`. Le champ
`request_url` inclut la query string : ne pas y placer d'informations
sensibles. Les requêtes `/healthz` restent comptabilisées dans les métriques
HTTP. Les logs applicatifs (démarrage, arrêt, erreurs) utilisent les mêmes
clés `date`, `level` et `message`.

```json
{"date":"2026-12-09T09:53:24Z","level":"info","message":"API call","@marker":["sourcecode","golang"],"appname":"/app","duration_ns":51209,"handler":"Default","hostname":"7b62ad83bd11","method":"GET","remote_addr":"172.17.0.1:55122","request_url":"/"}
```

## Build et publication

L'image est construite pour `linux/amd64` et `linux/arm64` et publiée sous
`ghcr.io/octo-technology/docker-images/metrics-app` par le workflow du dépôt.

La version suit la convention du dépôt : elle est déclarée littéralement
dans `.github/workflows/metrics-app.yml` (`image-tag`). L'option
`pass-build-metadata` du workflow générique la passe en build-arg `VERSION`
au Dockerfile, avec `SOURCE_DATE_EPOCH` (horodatage du commit construit).
La version est donc exposée à l'identique par le tag de l'image, le label OCI
`org.opencontainers.image.version`, le label `app_info` et la route
`/version`. Pour livrer une nouvelle version, incrémenter `image-tag` dans le
workflow.
