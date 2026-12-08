# Metrics app

Application autonome de démonstration pour les TP de supervision. Elle remplace
l'image `arnaudmz/metrics-app:1.7`, mais n'est pas une reconstruction de ses
sources et ne garantit pas la compatibilité avec toutes ses fonctionnalités.

```sh
docker build -t metrics-app:1.0.0 metrics-app
docker run --rm -p 8080:8080 metrics-app:1.0.0
```

Le serveur écoute sur le port 8080 :

- `GET /` indique l'adresse du client et le nom de l'hôte.
- `GET /healthz` vérifie que le serveur répond.
- `GET /metrics` expose les métriques Prometheus : `fake_load` (valeur simulée
  entre 0 et 100 à chaque collecte), `app_info`, les compteurs et durées des
  requêtes HTTP, ainsi que les métriques Go et du processus.

Les requêtes, y compris celles vers `/metrics`, sont comptabilisées après leur
traitement : une collecte apparaît donc dans la collecte suivante.

Chaque requête, sauf celles vers `/healthz`, produit sur la sortie standard une
ligne JSON `API call` avec notamment le handler (`Default`, `Metrics` ou
`NotFound`), l'adresse du client et la durée en nanosecondes. Les requêtes
`/healthz` restent comptabilisées dans les métriques HTTP. Le champ
`request_url` inclut les paramètres de requête : éviter d'y placer des
informations sensibles.

L'image est construite pour `linux/amd64` et `linux/arm64` par le workflow du
dépôt, puis publiée sous `ghcr.io/octo-technology/docker-images/metrics-app`.
La version affichée par `app_info` correspond au paramètre de construction
`APP_VERSION` du Dockerfile, également utilisé comme tag par le workflow.
