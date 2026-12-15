# 02 — Implementazione, sicurezza e automazione

## Evoluzione del repository

Fork di `GoogleCloudPlatform/microservices-demo`, branch `challenge/l2`, ambiente WSL2 con Docker Desktop e kind `ob-challenge` (context `kind-ob-challenge`, node `ob-challenge-control-plane`). I manifest iniziali sono stati applicati in `prova`, poi sostituiti dagli overlay `dev` e `prod`; `prova` è stato eliminato dopo la fase di analisi. I file effettivi nel fork sono la fonte autorevole.

```text
src/frontend/
  Dockerfile, main.go, middleware.go, metrics.go, metrics_test.go, go.mod, go.sum
kustomize/
  base/                         # manifest upstream + adattamenti
    kustomization.yaml
    frontend.yaml
    frontend-metrics.yaml
    cartservice.yaml
    redis-serviceaccount.yaml
    emailservice.yaml
    recommendationservice.yaml
  components/without-loadgenerator/
  components/non-public-frontend/
  overlays/dev/                 # namespace, ingress, kustomization, secret locale
  overlays/prod/
  monitoring/                   # namespace, SA, deployment, service, config, kustomization
  argocd/                       # namespace, manifest remoto v3.6.6
argocd/                         # project.yaml + 3 Application
.github/workflows/challenge-ci.yaml
.gitignore
```

## Containerizzazione del frontend

Il Dockerfile upstream era multi-stage. Builder `golang:1.27.0-alpine` già fissato a digest `sha256:4c9fe60190a2a3350ddc51de80d0224b8a6698d12bdfc999fee45ea9d6c46dbc`: copia go.mod/go.sum, `go mod download`, compila con GOOS/GOARCH e CGO_ENABLED=0. Runtime distroless static: fissato il digest dell'indice `sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a`, copia binario `/src/server`, template e statici; ENTRYPOINT `/src/server`. Multi-stage evita di includere toolchain e shell nel runtime. Il pinning rende deterministica la selezione delle basi ma non garantisce identità bit-per-bit o assenza di CVE.

Build custom-v1 e custom-v2 eseguite localmente, circa 44,2 MB (12,7 MB content size). custom-v2 caricata in kind e usata in DEV, mentre PROD manteneva l'immagine originale. Successivamente CI ha prodotto l'immagine GHCR; oggi DEV e PROD usano lo stesso digest finale. `IfNotPresent` consente il riuso dell'immagine nel nodo; con digest l'identità resta immutabile. Per gli altri workload si conservano le immagini upstream (tag v0.10.7, Redis `redis:alpine`); non tutti i tag sono immutabili.

## Kustomize e Ingress

Gli overlay includono `../../base`, namespace e ingress. `namespace` applica il namespace alle risorse namespaced; `replicas` imposta frontend a 1/2. PROD usa `../../components/without-loadgenerator`; entrambi gli overlay usano `../../components/non-public-frontend` dopo il pruning del 15 dicembre. Entrambi sovrascrivono l'immagine frontend tramite `images`:

```yaml
images:
  - name: us-central1-docker.pkg.dev/online-boutique-ci/microservices-demo/frontend
    newName: ghcr.io/sagso/microservices-demo/frontend
    digest: sha256:f2e95172da451257988855436b03e7d8b1a389f7207941bd08497f7732fa77a0
```

Ingress `networking.k8s.io/v1` con `ingressClassName: traefik`, regola host specifica, path `/`, `pathType: Prefix`, backend `frontend:80`. Traefik chart 43.1.0, service ClusterIP, accessibile dal port-forward locale 8080:80 (in precedenza 8088:80). Test Host header DEV/PROD 200 e host sconosciuto 404. Non richiede un LoadBalancer esterno né DNS pubblico; `.localhost` è riservato all'accesso locale. Nessun TLS configurato.

## ConfigMap

`configMapGenerator` nella base genera `frontend-config` da PRODUCT_CATALOG_SERVICE_ADDR, CURRENCY_SERVICE_ADDR e FRONTEND_MESSAGE. `frontend.yaml` usa `valueFrom.configMapKeyRef` per i tre valori. Gli overlay usano `behavior: merge` per personalizzare FRONTEND_MESSAGE. I nomi renderizzati osservati sono `frontend-config-kf2dk67g95` (DEV) e `frontend-config-k9g6b674ht` (PROD). La modifica del contenuto produce un hash diverso; Kustomize aggiorna il riferimento nel pod template e provoca un rollout. Non è un hot reload delle variabili d'ambiente.

## Secret Redis

La sorgente `redis-secret.env` viene generata separatamente per ciascun ambiente, con 32 byte random convertiti in esadecimale; `.gitignore` esclude `/kustomize/overlays/*/redis-secret.env`. Nella fase iniziale ogni overlay usava `secretGenerator` con hash. Dal 15 dicembre questo blocco è stato rimosso; il Secret `redis-credentials` viene creato per ciascun namespace tramite `kubectl create secret generic ... --from-env-file=...`, mantenendo credenziali distinte e verificate. Il repo-server non deve più avere accesso ai file locali. I vecchi Secret con hash sono stati conservati per le revisioni precedenti; non sono gestiti da Argo CD. Il nome stabile non innesca un rollout al cambio password: occorre una rotazione coordinata.

Cartservice legge REDIS_PASSWORD da `secretKeyRef` e REDIS_ADDR come `redis-cart:6379,password=$(REDIS_PASSWORD)`; l'ordine delle env è rilevante per l'espansione. Redis riceve REDIS_PASSWORD dallo stesso Secret e avvia `redis-server --requirepass $(REDIS_PASSWORD)`. Il codice C# upstream utilizza StackExchange.Redis attraverso `options.Configuration = redisAddress`. Le credenziali non sono state condivise. In entrambi gli ambienti: PING senza autenticazione restituisce NOAUTH; con `REDISCLI_AUTH="$REDIS_PASSWORD" redis-cli PING` restituisce PONG. Carrello verificato.

La password non è nel codice, ma è disponibile agli operatori autorizzati al Secret/exec e potenzialmente negli argomenti di processo; Base64 non è cifratura. Non vi sono TLS Redis, secret manager o rotazione coordinata; un cambio password può generare errori transitori e la sostituzione del pod Redis perde i dati. Il base standalone non basta più per un deploy funzionante: usare gli overlay e predisporre separatamente i Secret stabili.

## Sicurezza e RBAC

I workload upstream utilizzavano SA dedicati tranne Redis; aggiunto `redis-serviceaccount.yaml`, `automountServiceAccountToken: false`. Patch JSON6902 nella base imposta `automountServiceAccountToken: false` su tutti i Deployment e `serviceAccountName: redis-cart` su Redis. Verificato che i pod non montano più `kube-api-access-*`. I SecurityContext applicativi upstream prevedono non-root, filesystem read-only, drop ALL e no privilege escalation (verificare per ogni workload; non generalizzare a ogni container ausiliario). Prometheus ha SA dedicato, token disattivato, UID/GID/fsGroup 65534, seccomp RuntimeDefault, readOnlyRootFilesystem, capabilities drop ALL.

Non sono stati creati Role/RoleBinding aggiuntivi per l'applicazione perché non necessita dell'API Kubernetes. `auth can-i --list` con impersonation ha mostrato privilegi di base (discovery, self-subject reviews); `auth can-i get secrets` per frontend DEV e Redis DEV/PROD ha restituito no. Queste verifiche campionano identità, non rappresentano un audit di tutti i permessi; per audit completo includere i gruppi SA, verificare ClusterRoleBinding e admission. L'assenza del token non blocca accessi di rete. Traefik invece richiede accesso API per discovery; i suoi permessi sono gestiti dal chart.

## Pipeline CI/CD

Workflow dedicato `.github/workflows/challenge-ci.yaml`, push sul branch `challenge/l2`, path filter `src/frontend/**`, `kustomize/**`, `argocd/**`, workflow e `.gitignore`. I workflow upstream rimangono nel repository, ma non sono il percorso scelto per la challenge. Job `verify` con `contents: read`, checkout full history, diff tra `github.event.before` e `GITHUB_SHA` su `src/frontend/`. Se base indisponibile, build conservativa; se diff restituisce errore diverso da 1, fallisce. Output `frontend_changed` condiziona `publish`.

```mermaid
flowchart TD
  A[Push challenge/l2] --> B[Checkout e diff frontend]
  B --> C[Go test -v ./...]
  C --> D[Render Kustomize DEV PROD senza credenziali]
  D --> E[Render monitoring e Argo CD bootstrap; promtool]
  E --> F{Verify OK e frontend_changed true?}
  F -->|Sì| G[Buildx linux/amd64]
  G --> H[Login GHCR con GITHUB_TOKEN e packages write]
  H --> I[Push tag commit SHA e stampa digest]
  F -->|No, nessun cambio| J[Publish skipped]
  I --> K[Aggiornamento manuale overlay DEV]
  K --> L[Smoke test e metriche]
  L --> M[Promozione stesso digest PROD]
  M --> N[Commit manifest e CI verde]
  N --> O[Promozione gitops/release]
  O --> ACD[Argo CD auto sync]
  ACD --> K8S[Kubernetes rollout]
```

[Versione statica del diagramma](diagrams/02-implementazione-3.svg)

Go 1.27.1, actions/checkout@v7, actions/setup-go@v7 e docker/setup-buildx-action@v4 come nel workflow osservato. I test includono `TestFrontendMetrics` e test money/validator. Nella prima versione il job verifica generava password temporanee; la migrazione GitOps ha eliminato questa necessità. Il rendering degli overlay funziona senza credenziali. Il workflow ora valida anche il bootstrap Kustomize Argo CD; `argocd/**` attiva la CI, ma lo schema delle Application è stato validato tramite server dry-run nel cluster. Monitoring usa promtool nella stessa versione del server. Rendering non è schema validation completa lato API. Il job `publish` ha `packages: write`, usa token GitHub temporaneo, pubblica `ghcr.io/${GITHUB_REPOSITORY,,}/frontend:$GITHUB_SHA`, label source, file metadata Buildx e `jq` per recuperare il digest; non effettua deploy al cluster locale. La visibilità del package è stata impostata a public.

| Evidenza CI | Risultato |
|---|---|
| Prima build, commit 34acd8d | verify + publish riusciti; digest 84599558d6cd1f73997992e62e4c0e5351a1da50dcfdca442d5a3a69f964f035 |
| Ottimizzazione condizione | No frontend changes: build not required |
| Run #4, commit f96929a | Frontend changes detected; Success 3m16s; digest finale f2e95172… |
| Run #5, commit 8ca6ea6 | Success 44s; verify riuscito, publish Skipped |

![CI #4 — build e digest](evidence/ci-build.png)

![CI #5 — configurazioni validate, nessuna build](evidence/ci-final.png)

Continuous Integration automatizzata e Continuous Delivery con promozione manuale: il job publish non accede al cluster. L'operatore promuove lo SHA validato, Argo CD applica automaticamente il nuovo stato. Non è Continuous Deployment integralmente automatico dal commit sorgente; il digest viene selezionato manualmente. Il 15 dicembre sono stati provati adozione risorse, pruning, self healing, auto sync, rollout e rollback dichiarativo. Vedere [GitOps](09-gitops.md).
