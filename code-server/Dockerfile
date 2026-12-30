# Référence de l'ensemble des versions à utiliser pour l'installation des outils
FROM docker.io/prom/prometheus:v3.17.0 AS prometheus
FROM docker.io/prom/alertmanager:v0.35.1 AS alertmanager
FROM public.ecr.aws/aws-cli/aws-cli:2.44.10 AS aws-cli
FROM docker.io/library/docker:29.10.2-cli AS docker
FROM docker.io/docker/buildx-bin:0.39.1 AS buildx
FROM registry.k8s.io/kubectl:v1.38.0 AS kubectl
FROM ghcr.io/aquasecurity/trivy:0.77.0 AS trivy
FROM docker.io/derailed/k9s:v0.60.0 AS k9s
FROM ghcr.io/wagoodman/dive:v0.13.1 AS dive
FROM ghcr.io/grafana/k6:2.4.0 AS k6
FROM docker.io/alpine/helm:4.3.3 AS helm
FROM docker.io/hadolint/hadolint:v2.17.0-alpine AS hadolint
FROM docker.io/goodwithtech/dockle:v0.4.15 AS dockle
FROM gcr.io/k8s-skaffold/skaffold:v2.26.0 AS skaffold
FROM ghcr.io/opentofu/opentofu:1.13.14-minimal AS opentofu
FROM docker.io/hashicorp/terraform:1.17.3 AS terraform
FROM registry.gitlab.com/gitlab-org/cli:v1.119.0 AS gitlab-cli
FROM ghcr.io/astral-sh/uv:0.14.0 AS uv

# Base Ubuntu 26.04 LTS (resolute) en remplacement de 24.04 (noble).
# CACHE_BUST (bucket de semaine ISO injecté par la CI) fait partie de la clé de
# cache buildx : il force la ré-exécution de la couche apt au plus une fois par
# semaine, pour éviter de servir indéfiniment une couche figée avec des paquets
# obsolètes (ex. linux-libc-dev) et donc vulnérables.
FROM ghcr.io/coder/code-server:4.151.0-resolute
ARG TARGETOS
ARG TARGETARCH
ARG CACHE_BUST

# Nécessaire pour installer les paquets (UID numérique = root, requis par hadolint DL3066)
USER 0
WORKDIR /home/coder
ENV DEBIAN_FRONTEND=noninteractive TZ=Europe/Paris
# Mettre à jour les paquets et installer les dépendances
# Acquire::Retries : résilience réseau.
RUN echo "apt cache-bust: ${CACHE_BUST:-none}" && \
    apt-get -y -o Acquire::Retries=3 update && apt-get -y -o Acquire::Retries=3 install --no-install-recommends \
    git \
    vim \
    wget \
    htop \
    unzip \
    bash-completion \
    groff-base \
    gnupg2 \
    pass \
    bind9-utils \
    gettext-base \
    apache2-utils \
    emacs-nox \
    jq \
    ipcalc \
    xz-utils \
    gron \
    python3-pip \
    python3-venv \
    # Nettoyer les fichiers inutiles et supprimer les dépendances orphelines
    && apt-get -y autoremove --purge && apt-get clean && rm -rf /var/lib/apt/lists/* && \
    rm -f /etc/ssl/private/ssl-cert-snakeoil.key /etc/ssl/certs/ssl-cert-snakeoil.pem && \
    # Création d'alias python/pip => python3/pip3
    ln -s /usr/bin/python3 /usr/local/bin/python && \
    ln -s /usr/bin/pip3 /usr/local/bin/pip

# Use bash with pipefail for RUN commands that include pipelines (hadolint DL4006)
SHELL ["/bin/bash", "-o", "pipefail", "-c"]

# Install Claude Code (without claude.ai bootstrap)
ARG CLAUDE_CODE_VERSION="latest"
ENV CLAUDE_CODE_BUCKET="https://storage.googleapis.com/claude-code-dist-86c565f3-f756-42ad-8dfa-d59b1c096819/claude-code-releases"
RUN set -eux; \
    case "${TARGETARCH}" in \
        amd64) CLAUDE_ARCH="x64" ;; \
        arm64) CLAUDE_ARCH="arm64" ;; \
        *) echo "Unsupported architecture: ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    CLAUDE_PLATFORM="linux-${CLAUDE_ARCH}"; \
    if [ "${CLAUDE_CODE_VERSION}" = "latest" ]; then \
        CLAUDE_CODE_VERSION="$(wget -qO- "${CLAUDE_CODE_BUCKET}/latest")"; \
    fi; \
    MANIFEST_JSON="$(wget -qO- "${CLAUDE_CODE_BUCKET}/${CLAUDE_CODE_VERSION}/manifest.json")"; \
    CLAUDE_CHECKSUM="$(echo "${MANIFEST_JSON}" | jq -r ".platforms[\"${CLAUDE_PLATFORM}\"].checksum // empty")"; \
    if [ -z "${CLAUDE_CHECKSUM}" ]; then \
        echo "Platform ${CLAUDE_PLATFORM} not found in manifest for ${CLAUDE_CODE_VERSION}" >&2; \
        exit 1; \
    fi; \
    wget -qO /tmp/claude "${CLAUDE_CODE_BUCKET}/${CLAUDE_CODE_VERSION}/${CLAUDE_PLATFORM}/claude"; \
    echo "${CLAUDE_CHECKSUM}  /tmp/claude" | sha256sum -c -; \
    install -m 0755 /tmp/claude /usr/local/bin/claude; \
    rm -f /tmp/claude

# Et on revient à un utilisateur lambda pour la suite (UID numérique = coder, requis par hadolint DL3066)
USER 1000

# Install AWS CLI & docker-credential-ecr-login
COPY --from=aws-cli /usr/local /usr/local
ENV AWS_ECR_HELPER_VERSION="0.12.0"
ADD --chmod=755 --chown=root:root \
    https://amazon-ecr-credential-helper-releases.s3.us-east-2.amazonaws.com/${AWS_ECR_HELPER_VERSION}/${TARGETOS}-${TARGETARCH}/docker-credential-ecr-login \
    /usr/local/bin/docker-credential-ecr-login

# Installer docker & docker-compose
COPY --from=docker /usr/local/bin/docker /usr/local/bin/docker
COPY --from=docker /usr/local/bin/docker-compose /usr/local/lib/docker/cli-plugins/docker-compose
COPY --from=buildx /buildx /usr/local/lib/docker/cli-plugins/docker-buildx

# Installer cli tools
COPY --from=uv /uv /uvx /usr/local/bin/
COPY --from=kubectl /bin/kubectl /usr/local/bin/
COPY --from=trivy /usr/local/bin/trivy /usr/local/bin/
COPY --from=k9s /bin/k9s /usr/local/bin/
COPY --from=dive /usr/local/bin/dive /usr/local/bin/
COPY --from=k6 /usr/bin/k6 /usr/local/bin/
COPY --from=helm /usr/bin/helm /usr/local/bin/
COPY --from=hadolint /bin/hadolint /usr/local/bin/
COPY --from=dockle /usr/bin/dockle /usr/local/bin/
COPY --from=skaffold /usr/bin/skaffold /usr/local/bin/
COPY --from=opentofu /usr/local/bin/tofu /usr/local/bin/
COPY --from=terraform /bin/terraform /usr/local/bin/
COPY --from=gitlab-cli /usr/bin/glab /usr/local/bin/

# Install krew
ENV KREW_VERSION="v0.5.0"
# hadolint ignore=DL3003,SC2016
RUN KREW_BINARY="krew-${TARGETOS}_${TARGETARCH}" && \
    TMPDIR="$(mktemp -d)" && \
    cd "$TMPDIR" && \
    wget -q https://github.com/kubernetes-sigs/krew/releases/download/${KREW_VERSION}/${KREW_BINARY}.tar.gz && \
    tar zxvf "${KREW_BINARY}.tar.gz" && \
    ./${KREW_BINARY} install krew && \
    echo 'PATH="$HOME/.krew/bin:$PATH"' >> ~/.bash_profile && \
    echo 'PATH="$HOME/.krew/bin:$PATH"' >> ~/.zprofile && \
    cd ~ && rm -rf "$TMPDIR" && rm -f ~/.wget-hsts
# Install kapp
ENV KAPP_VERSION="v0.65.3"
ADD --chmod=755 --chown=root:root https://github.com/carvel-dev/kapp/releases/download/${KAPP_VERSION}/kapp-${TARGETOS}-${TARGETARCH} /usr/local/bin/kapp

# Installer kubectx
ENV KUBECTX_VERSION="v0.11.0"
ADD --chmod=755 --chown=root:root https://github.com/ahmetb/kubectx/releases/download/${KUBECTX_VERSION}/kubectx /usr/local/bin/kubectx
ADD --chmod=755 --chown=root:root https://github.com/ahmetb/kubectx/releases/download/${KUBECTX_VERSION}/kubens /usr/local/bin/kubens

# Installer kube-ps1
COPY bash_completion.sh /etc/bash_completion.d/kube.sh
ADD --chmod=755 https://raw.githubusercontent.com/jonmosco/kube-ps1/refs/heads/master/kube-ps1.sh /usr/local/bin/kube-ps1.sh

# Installer promtool + prometheus + alertmanager + amtool
COPY --from=prometheus /bin/prometheus /bin/promtool /usr/local/bin/
COPY --from=alertmanager /bin/alertmanager /bin/amtool /usr/local/bin/

# Définir le point d'entrée par défaut
CMD ["/bin/bash"]
