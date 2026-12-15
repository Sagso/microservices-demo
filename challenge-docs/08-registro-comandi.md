# 08 — Registro delle attività e dei comandi

Questo registro ricostruisce i comandi significativi dalle evidenze e dalla cronologia disponibili. Non è un audit shell completo: alcune istruzioni sono normalizzate, alcuni output sono sintetizzati, e non tutti i comandi di editing (`vim`) e tentativi intermedi sono conservati. I blocchi storici non sono da rieseguire in sequenza sul cluster finale. Per l'installazione usare il README; per la diagnosi usare il runbook. I valori riservati sono omessi. Tutte le date si riferiscono a dicembre 2026; timestamp nei log in UTC.

## A. Fork, laboratorio iniziale e analisi (4–6 dicembre)

```bash
git clone https://github.com/Sagso/microservices-demo.git
cd microservices-demo
git checkout -b challenge/l2
kind create cluster --name ob-challenge
kubectl --context kind-ob-challenge create namespace prova
kubectl --context kind-ob-challenge apply -n prova -f release/kubernetes-manifests.yaml
kubectl --context kind-ob-challenge get pods -n prova
kubectl --context kind-ob-challenge get svc -n prova
kubectl --context kind-ob-challenge port-forward -n prova svc/frontend-external 8080:80
```

Fork e branch creati; applicazione raggiungibile localhost:8080. 12 pod applicativi iniziali, `frontend-external` LoadBalancer senza IP esterno. Email/recommendation hanno mostrato restart già nella fase iniziale.

```bash
grep -n -A 1 -E 'name: [A-Z_]*ADDR' kubernetes-manifests/*.yaml
kubectl --context kind-ob-challenge get svc -n prova \
  -o custom-columns='SERVICE:.metadata.name,TYPE:.spec.type,PORT:.spec.ports[*].port,TARGETPORT:.spec.ports[*].targetPort,SELECTOR:.spec.selector'
kubectl --context kind-ob-challenge get endpointslices -n prova
kubectl --context kind-ob-challenge get pods -n prova -o wide --show-labels
kubectl --context kind-ob-challenge run dns-test -n prova --image=busybox:1.36 --restart=Never -it --rm -- sh
```

Nel pod BusyBox:

```sh
cat /etc/resolv.conf
nslookup emailservice
nslookup frontend
nslookup redis-cart
nslookup emailservice.prova.svc.cluster.local.
nc -zv -w 3 emailservice 5000
nc -zv -w 3 frontend 80
nc -zv -w 3 redis-cart 6379
wget -S -O /dev/null http://frontend:80/
printf '*1\r\n$4\r\nPING\r\n' | nc -w 3 redis-cart 6379
exit
```

Risultati: Service e pod coerenti; email ClusterIP 10.96.187.161, frontend 10.96.194.42, Redis 10.96.47.64 (IP virtuali storici). CoreDNS 10.96.0.10. Risoluzione FQDN corretta, NXDOMAIN per alcuni suffissi di ricerca; TCP open, HTTP 200, Redis +PONG (prima di AUTH).

```bash
grep -n -E 'service |rpc ' protos/*.proto
grep -Rn 'EMAIL_SERVICE_ADDR' src/checkoutservice/
grep -Rn 'SendOrderConfirmation' src/checkoutservice/
grep -nE 'emailSvcAddr|emailSvcConn' src/checkoutservice/main.go
grep -Rn --include='*.py' 'def SendOrderConfirmation' src/emailservice/
```

Contratti RPC e flusso checkout → email ricostruiti; vedi architettura. Non è stato utilizzato grpcurl per invocazione diretta.

## B. Kustomize e Ingress (6–7 dicembre)

```bash
mkdir -p kustomize/overlays/{dev,prod}
# Creazione namespace.yaml e kustomization.yaml per ciascun overlay
kubectl kustomize kustomize/overlays/dev > /tmp/dev.yaml
kubectl kustomize kustomize/overlays/prod > /tmp/prod.yaml
kubectl --context kind-ob-challenge apply -k kustomize/overlays/dev
kubectl --context kind-ob-challenge apply -k kustomize/overlays/prod
kubectl --context kind-ob-challenge port-forward -n dev svc/frontend 8081:80
kubectl --context kind-ob-challenge port-forward -n prod svc/frontend 8082:80
```

Un rendering iniziale fallì per percorso relativo errato da dentro la directory overlay; risolto con `kubectl kustomize .` e `kubectl kustomize ../prod`. 12 Deployment DEV e 11 PROD, 12 pod ciascuno, frontend 1/2. Test browser: articolo inserito in DEV assente in PROD; ordini simulati riusciti. I file temporanei di questa fase precedono i Secret: oggi non salvare rendering con credenziali in chiaro/Base64.

```bash
kubectl --context kind-ob-challenge get ingressclass
kubectl --context kind-ob-challenge get ingress -A
helm repo add traefik https://traefik.github.io/charts
helm repo update
helm upgrade --install traefik traefik/traefik --kube-context kind-ob-challenge \
  --namespace traefik --create-namespace --set service.spec.type=ClusterIP \
  --set ingressClass.enabled=true --set ingressClass.isDefaultClass=false \
  --set providers.kubernetesIngress.enabled=true
kubectl --context kind-ob-challenge get pods,svc -n traefik
kubectl --context kind-ob-challenge get ingressclass
# Aggiunta ingress.yaml ai due overlay e apply -k
kubectl --context kind-ob-challenge port-forward -n traefik svc/traefik 8088:80
curl -s -o /dev/null -w '%{http_code}\n' -H 'Host: dev.boutique.localhost' http://127.0.0.1:8088/
curl -s -o /dev/null -w '%{http_code}\n' -H 'Host: prod.boutique.localhost' http://127.0.0.1:8088/
curl -s -o /dev/null -w '%{http_code}\n' -H 'Host: test.boutique.localhost' http://127.0.0.1:8088/
```

Helm non era installato inizialmente; usato script ufficiale get-helm-3, mancava tar, poi Helm reso operativo. Chart installato 43.1.0; HTTP 200, 200, 404. La procedura finale fissa esplicitamente la versione chart.

## C. Docker build, rollout e ConfigMap (9 dicembre)

```bash
cat src/frontend/Dockerfile
docker build -t online-boutique/frontend:custom-v1 -f src/frontend/Dockerfile src/frontend/
docker image inspect online-boutique/frontend:custom-v1 --format 'OS: {{.Os}} | Architecture: {{.Architecture}} | Size: {{.Size}} bytes'
docker buildx imagetools inspect gcr.io/distroless/static:latest
# modifica FROM runtime con digest
docker build -t online-boutique/frontend:custom-v2 -f src/frontend/Dockerfile src/frontend/
docker images online-boutique/frontend
kind load docker-image online-boutique/frontend:custom-v2 --name ob-challenge
docker exec ob-challenge-control-plane crictl images | grep online-boutique/frontend
# DEV overlay images: custom-v2; PROD invariato
kubectl kustomize kustomize/overlays/dev | grep 'image:.*frontend'
kubectl --context kind-ob-challenge apply -k kustomize/overlays/dev
kubectl --context kind-ob-challenge rollout status deployment/frontend -n dev
kubectl --context kind-ob-challenge get pods -n dev -l app=frontend \
  -o custom-columns='POD:.metadata.name,IMAGE:.spec.containers[*].image,READY:.status.containerStatuses[*].ready,IMAGE_ID:.status.containerStatuses[*].imageID'
kubectl --context kind-ob-challenge rollout history deployment/frontend -n dev
kubectl --context kind-ob-challenge get rs -n dev -l app=frontend
```

Build custom-v1 161,8s, linux/amd64, 44.218.840 byte; custom-v2 44,2MB, runtime import digest 54f5278e81fdb6a16099b75ec70b0b04e669d13e6d4be7d166d3de46f4c5f15c. Il digest runtime di un'immagine importata non coincide necessariamente con image ID Docker. DEV revision 2, PROD revision 1. Browser funzionante.

```bash
kubectl --context kind-ob-challenge get configmap,secret -n dev
cat kustomize/base/frontend.yaml
grep -Rn --include='*.go' 'FRONTEND_MESSAGE' src/frontend/
# aggiunta generator base, configMapKeyRef, merge overlay
git diff
kubectl kustomize kustomize/base > /tmp/base.yaml
kubectl --context kind-ob-challenge apply -k kustomize/overlays/dev
kubectl --context kind-ob-challenge rollout status deployment/frontend -n dev
kubectl --context kind-ob-challenge get configmap -n dev
kubectl --context kind-ob-challenge describe configmap frontend-config-kf2dk67g95 -n dev
kubectl --context kind-ob-challenge apply -k kustomize/overlays/prod
```

Messaggi differenziati nel browser. ConfigMap hash base mkgfc4hmm7, DEV kf2dk67g95, PROD k9g6b674ht.

## D. Redis AUTH (10 dicembre)

```bash
cat kustomize/base/cartservice.yaml
grep -Rn --include='*.cs' 'REDIS_ADDR' src/cartservice/
cat src/cartservice/src/Startup.cs
grep -Ri --include='*.csproj' 'redis' src/cartservice/
# aggiunta /kustomize/overlays/*/redis-secret.env al .gitignore
(umask 077; printf 'REDIS_PASSWORD=%s\n' "$(openssl rand -hex 32)" > kustomize/overlays/dev/redis-secret.env)
(umask 077; printf 'REDIS_PASSWORD=%s\n' "$(openssl rand -hex 32)" > kustomize/overlays/prod/redis-secret.env)
git check-ignore -v kustomize/overlays/dev/redis-secret.env kustomize/overlays/prod/redis-secret.env
# aggiunta secretGenerator, env e args Redis/cartservice
kubectl kustomize kustomize/overlays/dev | grep -A 3 '^kind: Secret$'
kubectl kustomize kustomize/overlays/dev | grep -A 3 'secretKeyRef:'
kubectl --context kind-ob-challenge apply -k kustomize/overlays/dev --dry-run=server
kubectl --context kind-ob-challenge apply -k kustomize/overlays/dev
kubectl --context kind-ob-challenge exec -n dev deployment/redis-cart -- redis-cli PING
kubectl --context kind-ob-challenge exec -n dev deployment/redis-cart -- sh -c 'REDISCLI_AUTH="$REDIS_PASSWORD" redis-cli PING'
kubectl --context kind-ob-challenge apply -k kustomize/overlays/prod
```

Secret DEV redis-credentials-bhk97f7529 e PROD redis-credentials-9d69b24h8t, non committati. NOAUTH/PONG DEV, test carrello DEV/PROD. Ripetuti anche in PROD il 13 dicembre. Non rigenerare questi file su un ambiente già attivo senza piano di rotazione.

## E. Probe e sicurezza (10–13 dicembre)

```bash
kubectl --context kind-ob-challenge logs -n dev recommendationservice-59654c7cb9-xnwhp --previous --tail=100
kubectl --context kind-ob-challenge describe node ob-challenge-control-plane
kubectl --context kind-ob-challenge get pods -A -o wide | grep -E 'emailservice|recommendationservice'
docker exec ob-challenge-control-plane timeout 3 bash -c 'echo > /dev/tcp/10.244.0.31/8080 && echo TCP_OK'
kubectl --context kind-ob-challenge rollout restart deployment/emailservice deployment/recommendationservice -n dev
kubectl --context kind-ob-challenge delete namespace prova
# patch timeout e consolidamento manifest, successiva startupProbe (runbook A)
kubectl --context kind-ob-challenge apply -k kustomize/overlays/dev --dry-run=server
kubectl --context kind-ob-challenge apply -k kustomize/overlays/dev
kubectl --context kind-ob-challenge apply -k kustomize/overlays/prod
docker stop ob-challenge-control-plane
docker start ob-challenge-control-plane
kubectl --context kind-ob-challenge get pods -A
```

Test cold start 34/34 Ready e restart stabili; il test TCP aveva Connection refused durante il crash. Comandi dettagliati e limiti diagnostici nel runbook A.

```bash
kubectl --context kind-ob-challenge get pods -n dev -o custom-columns='POD:.metadata.name,SERVICEACCOUNT:.spec.serviceAccountName,AUTOMOUNT:.spec.automountServiceAccountToken'
kubectl --context kind-ob-challenge get roles,rolebindings -n dev
kubectl --context kind-ob-challenge get roles,rolebindings -n prod
kubectl --context kind-ob-challenge auth can-i --list --as=system:serviceaccount:dev:frontend -n dev
kubectl --context kind-ob-challenge auth can-i --list --as=system:serviceaccount:dev:frontend -n prod
kubectl --context kind-ob-challenge auth can-i --list --as=system:serviceaccount:dev:default -n dev
kubectl --context kind-ob-challenge auth can-i get secrets --as=system:serviceaccount:dev:frontend -n dev
kubectl --context kind-ob-challenge get pods -n dev -o custom-columns='POD:.metadata.name,VOLUMES:.spec.volumes[*].name'
git grep -n -i -E 'KUBERNETES_SERVICE_HOST|InClusterConfig|load_incluster_config|kubernetes.default.svc|client-go' -- src/
# aggiunta SA Redis e patch base
kubectl kustomize kustomize/overlays/dev | grep -c 'automountServiceAccountToken: false'
kubectl kustomize kustomize/overlays/prod | grep -c 'automountServiceAccountToken: false'
kubectl --context kind-ob-challenge apply -k kustomize/overlays/dev
kubectl --context kind-ob-challenge apply -k kustomize/overlays/prod
```

13 occorrenze false DEV, 12 PROD (Deployment + SA Redis). Pod senza volume token API, cartservice/Redis funzionanti; test RBAC e Redis AUTH dettagliati in runbook.

## F. CI, pubblicazione e rollback (14 dicembre)

```bash
ls .github/workflows
git branch --show-current
head -20 src/frontend/go.mod
find src/frontend -name '*_test.go'
cat .github/workflows/ci-pr.yaml
# creazione challenge-ci.yaml
# staging esplicito, controllo secret
git check-ignore -v kustomize/overlays/dev/redis-secret.env kustomize/overlays/prod/redis-secret.env
git add .gitignore .github/workflows/challenge-ci.yaml kustomize/base/ kustomize/overlays/ src/frontend/Dockerfile
git ls-files -- 'kustomize/overlays/*/redis-secret.env'
git commit -m 'feat: implement L2 challenge infrastructure, security and CI pipeline'
git push -u origin challenge/l2
```

Il messaggio commit effettivo includeva body dettagliato, qui riportato solo subject. Primo push fallito perché password GitHub non supportata; fine-grained PAT con accesso repository, Contents/Workflows read-write, Metadata read-only; inserito nel prompt locale. CI 34acd8d verde, package reso pubblico. Aggiornamento digest DEV/PROD con apply, rollout e IMAGE_ID; successivo workflow ottimizzato con rilevamento cambi. Il rollback da immagine inesistente è documentato integralmente nel runbook B, inclusi revision 5→6→7 e HTTP200 durante fault.

## G. Instrumentation e CI positiva (14 dicembre)

```bash
kubectl --context kind-ob-challenge logs -n dev deployment/frontend --tail=10
kubectl --context kind-ob-challenge logs -n dev deployment/checkoutservice --tail=10
kubectl --context kind-ob-challenge logs -n dev deployment/recommendationservice --tail=10
git grep -n -i -E 'prometheus|promhttp|/metrics|MeterProvider|CounterVec|HistogramVec' -- src/ ':!**/go.sum' ':!**/package-lock.json'
git grep -n -i -E 'prometheus|metrics|scrape' -- kustomize/
ls -la src/frontend/
git grep -n 'request complete' -- src/frontend/
git grep -n -E 'NewRouter|HandleFunc|\.Use\(|ListenAndServe' -- src/frontend/
go version
cat src/frontend/middleware.go
sed -n '130,185p' src/frontend/main.go
# creazione metrics.go e metrics_test.go, modifiche main.go/middleware.go
docker run --rm -e GOTOOLCHAIN=auto -v "$PWD/src/frontend:/src" -w /src golang:1.27.0-alpine sh -ec '
  go get github.com/prometheus/client_golang@v1.23.2
  go mod tidy
  gofmt -w metrics.go metrics_test.go middleware.go main.go
  go test -v ./...
'
git status --short
git --no-pager diff --stat
ls -lh -- ./-l ./-n ./-o
rm -- ./-l ./-n ./-o
git --no-pager diff -- src/frontend/go.mod
git add src/frontend/metrics.go src/frontend/metrics_test.go src/frontend/middleware.go src/frontend/main.go src/frontend/go.mod src/frontend/go.sum
git diff --cached --stat
git diff --cached --check
git commit -m 'feat: instrument frontend with Prometheus application metrics'
git push origin challenge/l2
```

Go non installato, toolchain scaricata dentro Docker. Test tutti PASS; tre file accidentali vuoti rimossi dopo verifica. Staging 6 file, 210 insertions / 185 deletions. CI #4 3m16s, commit f96929a, `Frontend changes detected: build required`, digest finale `f2e95172da451257988855436b03e7d8b1a389f7207941bd08497f7732fa77a0`.

## H. Observability DEV e PROD (14 dicembre)

```bash
# modifica digest overlay DEV
kubectl kustomize kustomize/overlays/dev | grep 'image:.*frontend'
kubectl --context kind-ob-challenge apply -k kustomize/overlays/dev
kubectl --context kind-ob-challenge rollout status deployment/frontend -n dev --timeout=120s
kubectl --context kind-ob-challenge get pods -n dev -l app=frontend -o custom-columns='POD:.metadata.name,READY:.status.containerStatuses[*].ready,IMAGE_ID:.status.containerStatuses[*].imageID'
kubectl --context kind-ob-challenge logs -n dev deployment/frontend | grep -i 'metrics server'
kubectl --context kind-ob-challenge port-forward -n dev deployment/frontend 9091:9090
curl -s http://localhost:9091/metrics
# creazione frontend-metrics.yaml e registrazione base
kubectl --context kind-ob-challenge apply -k kustomize/overlays/dev
kubectl --context kind-ob-challenge get svc frontend-metrics -n dev
kubectl --context kind-ob-challenge get endpointslices -n dev -l kubernetes.io/service-name=frontend-metrics
kubectl --context kind-ob-challenge get pods -n dev -l app=frontend -o wide
kubectl --context kind-ob-challenge run metrics-test -n dev --image=busybox:1.36 --restart=Never -it --rm -- sh
```

Dentro BusyBox: `nslookup frontend-metrics.dev.svc.cluster.local`, `wget -qO- http://frontend-metrics.dev.svc.cluster.local:9090/metrics`, `exit`. IP .31, conteggio 1583. Creazione sei file `kustomize/monitoring/`.

```bash
kubectl kustomize kustomize/monitoring
docker run --rm --entrypoint /bin/promtool \
  -v "$PWD/kustomize/monitoring/prometheus.yml:/tmp/prometheus.yml:ro" \
  prom/prometheus:v3.17.0 check config /tmp/prometheus.yml
kubectl --context kind-ob-challenge apply -k kustomize/monitoring
kubectl --context kind-ob-challenge get pods,svc,configmap,sa -n monitoring
kubectl --context kind-ob-challenge logs -n monitoring deployment/prometheus --tail=40
kubectl --context kind-ob-challenge port-forward -n monitoring svc/prometheus 9090:9090
```

Promtool SUCCESS, pod 1/1, Prometheus log TSDB started, frontend-dev 1/1 UP, query e caso HTTP500 (runbook C). Aggiornamento digest PROD e aggiunta job frontend-prod.

```bash
kubectl kustomize kustomize/overlays/prod | grep 'image:.*frontend'
kubectl --context kind-ob-challenge apply -k kustomize/overlays/prod
kubectl --context kind-ob-challenge rollout status deployment/frontend -n prod --timeout=120s
kubectl --context kind-ob-challenge get pods -A -l app=frontend -o custom-columns='NAMESPACE:.metadata.namespace,POD:.metadata.name,READY:.status.containerStatuses[*].ready,IMAGE_ID:.status.containerStatuses[*].imageID'
kubectl --context kind-ob-challenge get svc frontend-metrics -n prod
kubectl --context kind-ob-challenge get endpointslices -n prod -l kubernetes.io/service-name=frontend-metrics
# modifica prometheus.yml, validazione promtool e apply monitoring come sopra
```

DEV pod frontend-5c8dc945b-mvn8k, PROD frontend-564574d77b-b6dll e frontend-564574d77b-wpvhr, tutti Ready e stesso digest. PROD endpoints .34,.35. Screenshot 3/3 UP, contatori 5742/2/3, poi aumento in PROD confermato dopo navigazione. Le singole query e le evidenze sono in Observability.

```bash
# aggiunta validate monitoring manifests e promtool al job verify
cat .github/workflows/challenge-ci.yaml
git add .github/workflows/challenge-ci.yaml kustomize/base/frontend-metrics.yaml \
  kustomize/base/kustomization.yaml kustomize/overlays/dev/kustomization.yaml \
  kustomize/overlays/prod/kustomization.yaml kustomize/monitoring/
git diff --cached --stat
git diff --cached --check
git ls-files -- 'kustomize/overlays/*/redis-secret.env'
sed -i 's/[[:blank:]]\+$//' .github/workflows/challenge-ci.yaml
sed -i 's/[[:blank:]]\+$//' kustomize/overlays/dev/kustomization.yaml
git add .github/workflows/challenge-ci.yaml kustomize/overlays/dev/kustomization.yaml
git diff --cached --check
git ls-files -- 'kustomize/overlays/*/redis-secret.env'
git commit -m 'feat: implement Prometheus monitoring across DEV and PROD'
git push origin challenge/l2
```

Whitespace rimossi dopo segnalazione; controlli vuoti; ultima CI #5 commit 8ca6ea6, 44s Success e publish Skipped. La nuova validazione monitoring è inclusa nel job verify. Stato repository finale da confermare con `git status --short` prima della consegna. Nessuna altra modifica implementativa necessaria salvo esiti della revisione.

## I. Migrazione Secret e bootstrap Argo CD (15 dicembre)

Comandi storici ricostruiti dagli output della sessione, senza valori sensibili. Non rieseguire in blocco su cluster già attivo. `K=kind-ob-challenge` abbrevia il contesto.

```bash
K=kind-ob-challenge
git status
git branch --show-current
kubectl --context "$K" get pods -A
docker stats --no-stream
kubectl --context "$K" describe node ob-challenge-control-plane | sed -n '/Allocated resources:/,/Events:/p'
kubectl --context "$K" get secrets -n dev
kubectl --context "$K" get secrets -n prod
cat kustomize/overlays/{dev,prod}/kustomization.yaml
```

Prima del provisioning stabile, confronto protetto (nessuna stampa della password) e creazione, eseguiti con tracing disattivato:

```bash
(
  set +x
  set -euo pipefail
  for ENV in dev prod; do
    case "$ENV" in
      dev) OLD_SECRET=redis-credentials-bhk97f7529 ;;
      prod) OLD_SECRET=redis-credentials-9d69b24h8t ;;
    esac
    CURRENT=$(kubectl --context "$K" get secret "$OLD_SECRET" -n "$ENV" -o jsonpath='{.data.REDIS_PASSWORD}')
    EXPECTED=$(kubectl --context "$K" create secret generic redis-credentials -n "$ENV" --from-env-file="kustomize/overlays/$ENV/redis-secret.env" --dry-run=client -o jsonpath='{.data.REDIS_PASSWORD}')
    if [ -z "$CURRENT" ] || [ "$CURRENT" != "$EXPECTED" ]; then
      echo "$ENV: credential mismatch"; exit 1
    fi
    echo "$ENV: credentials verified"
    kubectl --context "$K" create secret generic redis-credentials -n "$ENV" --from-env-file="kustomize/overlays/$ENV/redis-secret.env"
  done
)
# rimozione secretGenerator dai due overlay
for ENV in dev prod; do
  kubectl kustomize "kustomize/overlays/$ENV" | grep -A 3 'secretKeyRef:'
  kubectl --context "$K" apply -k "kustomize/overlays/$ENV" --dry-run=server
  kubectl --context "$K" apply -k "kustomize/overlays/$ENV"
  kubectl --context "$K" rollout status deployment/redis-cart -n "$ENV" --timeout=120s
  kubectl --context "$K" rollout status deployment/cartservice -n "$ENV" --timeout=120s
  kubectl --context "$K" get pods -n "$ENV"
  kubectl --context "$K" get deployment cartservice redis-cart -n "$ENV" -o custom-columns='DEPLOYMENT:.metadata.name,SECRET:.spec.template.spec.containers[*].env[*].valueFrom.secretKeyRef.name'
  kubectl --context "$K" exec -n "$ENV" deployment/redis-cart -- redis-cli PING
  kubectl --context "$K" exec -n "$ENV" deployment/redis-cart -- sh -c 'REDISCLI_AUTH="$REDIS_PASSWORD" redis-cli PING'
done
# rimozione generazione e rm del file env dalla CI
git diff --check
git diff --stat
kubectl kustomize kustomize/overlays/dev > /dev/null
kubectl kustomize kustomize/overlays/prod > /dev/null
git check-ignore -v kustomize/overlays/{dev,prod}/redis-secret.env
git ls-files -- kustomize/overlays/{dev,prod}/redis-secret.env
git add .github/workflows/challenge-ci.yaml kustomize/overlays/{dev,prod}/kustomization.yaml
git commit -m "refactor: decouple Redis secrets from Kustomize for GitOps"
git push origin challenge/l2
```

CI verde, build skipped. Bootstrap dichiarativo:

```bash
mkdir -p kustomize/argocd
# scrittura namespace.yaml e kustomization.yaml con manifest remoto v3.6.6
kubectl kustomize kustomize/argocd > /tmp/argocd.yaml
grep '^kind:' /tmp/argocd.yaml | sort | uniq -c
grep -E '^[[:space:]]+image:' /tmp/argocd.yaml | sort -u
kubectl --context "$K" apply --server-side -k kustomize/argocd
kubectl --context "$K" get pods -n argocd -w
kubectl --context "$K" get pods,svc -n argocd
kubectl --context "$K" get crd | grep argoproj.io
docker stats --no-stream
# terminale separato
kubectl --context "$K" port-forward -n argocd svc/argocd-server 8083:443
# password iniziale, SOLO terminale privato (non registrare output)
kubectl --context "$K" get secret argocd-initial-admin-secret -n argocd -o jsonpath='{.data.password}' | base64 -d
echo
# scrittura argocd/project.yaml
mkdir -p argocd
kubectl --context "$K" apply -f argocd/project.yaml --dry-run=server
kubectl --context "$K" apply -f argocd/project.yaml
kubectl --context "$K" get appprojects -n argocd
# aggiunta validazione bootstrap alla CI
git add .github/workflows/challenge-ci.yaml argocd/project.yaml kustomize/argocd/{namespace,kustomization}.yaml
git diff --cached --check
git diff --cached --stat
git commit -m "feat: bootstrap Argo CD and configure GitOps project"
git push origin challenge/l2
# CI verde
git log -1 --oneline
git branch gitops/release d75465ad
git push -u origin gitops/release
git ls-remote --heads origin challenge/l2 gitops/release
```

## J. Adozione DEV, pruning, self healing, auto sync e revert (15 dicembre)

```bash
# Application DEV inizialmente con automated.enabled=false
kubectl --context "$K" apply -f argocd/boutique-dev.yaml --dry-run=server
kubectl --context "$K" apply -f argocd/boutique-dev.yaml
kubectl --context "$K" get applications -n argocd
kubectl --context "$K" get svc frontend-external -n dev
kubectl --context "$K" get ingress -n dev
kubectl --context "$K" get deployment frontend -n dev -o jsonpath='{.metadata.annotations.argocd\.argoproj\.io/tracking-id}'
# UI: DIFF, sync manuale senza prune, force, replace
kubectl --context "$K" get pods -n dev
kubectl --context "$K" get deployment frontend -n dev -o jsonpath='{.metadata.annotations.argocd\.argoproj\.io/tracking-id}'
cat kustomize/components/non-public-frontend/kustomization.yaml
kubectl --context "$K" get deployment traefik -n traefik -o jsonpath='{.spec.template.spec.containers[0].args}'
kubectl --context "$K" get ingress frontend-ingress -n dev -o jsonpath='{.status}'
kubectl --context "$K" get svc traefik -n traefik -o wide
kubectl --context "$K" logs -n traefik deployment/traefik --tail=100
helm get values traefik --kube-context "$K" -n traefik
# aggiunta component non-public-frontend in DEV
kubectl kustomize kustomize/overlays/dev > /tmp/dev.yaml
grep -n 'name: frontend-external' /tmp/dev.yaml
git add kustomize/overlays/dev/kustomization.yaml
git commit -m "refactor: remove redundant frontend LoadBalancer in DEV"
git push origin challenge/l2
# CI verde
git push origin df21f888:refs/heads/gitops/release
kubectl --context "$K" get application boutique-dev -n argocd -o jsonpath='{range .status.resources[?(@.requiresPruning==true)]}{.kind}{"\t"}{.namespace}{"\t"}{.name}{"\n"}{end}'
# UI: sync con prune, conferma solo frontend-external
kubectl --context "$K" get svc frontend-external -n dev
# NotFound; 8088 occupata, port-forward su 8080
kubectl --context "$K" port-forward -n traefik svc/traefik 8080:80
# altro terminale
curl -s -o /dev/null -w '%{http_code}\n' -H 'Host: dev.boutique.localhost' http://127.0.0.1:8080/
# modifica syncPolicy nel file Application; primo dry-run fallito per indentazione, poi corretto
kubectl --context "$K" apply -f argocd/boutique-dev.yaml --dry-run=server
kubectl --context "$K" apply -f argocd/boutique-dev.yaml
kubectl --context "$K" get application boutique-dev -n argocd -o jsonpath='{.spec.syncPolicy}'
# terminale watch
kubectl --context "$K" get deployment frontend -n dev -w
# altro terminale
kubectl --context "$K" scale deployment/frontend --replicas=2 -n dev
kubectl --context "$K" get applications -n argocd
kubectl --context "$K" get application boutique-dev -n argocd -o jsonpath='{.status.operationState.operation.initiatedBy}'
```

Self healing: 1/1 → 1/2 → 1/1, initiatedBy automated true. Test Auto Sync e rollback:

```bash
# modifica FRONTEND_MESSAGE=Development Environment - GitOps
kubectl kustomize kustomize/overlays/dev > /tmp/dev.yaml
grep -E 'FRONTEND_MESSAGE:|name: frontend-config-' /tmp/dev.yaml
git diff --check
git add kustomize/overlays/dev/kustomization.yaml
git commit -m "test: validate automated GitOps deployment in DEV"
git push origin challenge/l2
# CI verde; prova printenv fallita per immagine distroless
kubectl --context "$K" get configmap frontend-config-kf2dk67g95 -n dev -o jsonpath='{.data.FRONTEND_MESSAGE}'
curl -fsS http://dev.boutique.localhost:8080/ | grep -F 'Development Environment'
# watch in terminale separato
kubectl --context "$K" get pods -n dev -l app=frontend -w
# promozione dal terminale principale
git push origin 30969235:refs/heads/gitops/release
kubectl --context "$K" rollout status deployment/frontend -n dev --timeout=120s
kubectl --context "$K" get configmap -n dev
kubectl --context "$K" get application boutique-dev -n argocd -o jsonpath='{.status.sync.revision}{"\n"}{.status.operationState.operation.initiatedBy}{"\n"}{.status.operationState.phase}{"\n"}'
curl -fsS http://dev.boutique.localhost:8080/ | grep -F 'Development Environment - GitOps'
git revert --no-edit 30969235
git push origin challenge/l2
# CI verde
git push origin 0c786cbb:refs/heads/gitops/release
git ls-remote --heads origin challenge/l2 gitops/release
kubectl --context "$K" get application boutique-dev -n argocd -o jsonpath='Revision: {.status.sync.revision}{"\n"}Sync: {.status.sync.status}{"\n"}Operation: {.status.operationState.phase}{"\n"}Message: {.status.operationState.message}{"\n"}'
curl -fsS http://dev.boutique.localhost:8080/ | grep -F 'class="h-free-shipping"'
```

Rollback confermato dal messaggio originale dopo prima risposta ancora con - GitOps. I comandi `rollout status` e lettura ConfigMap sono stati proposti come verifica del rollback; non è disponibile il relativo output integrale. Nessuna manipolazione live per risolvere la differenza.

## K. Estensione PROD e Monitoring, consolidamento (15 dicembre)

```bash
# Application PROD con automated.enabled=false
kubectl --context "$K" apply -f argocd/boutique-prod.yaml --dry-run=server
kubectl --context "$K" apply -f argocd/boutique-prod.yaml
# UI DIFF solo tracking; sync senza prune
kubectl --context "$K" get applications -n argocd
kubectl --context "$K" get pods -n prod
kubectl --context "$K" get svc frontend-external -n prod -o jsonpath='{.metadata.annotations.argocd\.argoproj\.io/tracking-id}{"\n"}'
# annotazioni Namespace dev/prod/monitoring; aggiunta component non-public-frontend in PROD
for ENV in dev prod; do kubectl kustomize "kustomize/overlays/$ENV" > /dev/null && echo "$ENV: OK"; done
kubectl kustomize kustomize/monitoring > /dev/null && echo 'Monitoring: OK'
git diff --check
git add kustomize/overlays/{dev,prod}/namespace.yaml kustomize/monitoring/namespace.yaml kustomize/overlays/prod/kustomization.yaml
git diff --cached --stat
git commit -m "refactor: protect namespaces and remove redundant PROD LoadBalancer"
git push origin challenge/l2
# CI/promozione
git push origin 51a8b306:refs/heads/gitops/release
kubectl --context "$K" get namespace dev -o jsonpath='{.metadata.annotations.argocd\.argoproj\.io/sync-options}{"\n"}'
kubectl --context "$K" get application boutique-prod -n argocd -o jsonpath='{range .status.resources[?(@.requiresPruning==true)]}{.kind}{"\t"}{.namespace}{"\t"}{.name}{"\n"}{end}'
# UI: sync con prune solo frontend-external PROD
kubectl --context "$K" get svc frontend-external -n prod
kubectl --context "$K" get namespace prod -o jsonpath='{.metadata.annotations.argocd\.argoproj\.io/sync-options}{"\n"}'
curl -s -o /dev/null -w '%{http_code}\n' -H 'Host: prod.boutique.localhost' http://127.0.0.1:8080/
# modifica policy PROD
kubectl --context "$K" apply -f argocd/boutique-prod.yaml --dry-run=server
kubectl --context "$K" apply -f argocd/boutique-prod.yaml
# Application Monitoring con auto sync inizialmente disabilitato
kubectl --context "$K" apply -f argocd/boutique-monitoring.yaml --dry-run=server
kubectl --context "$K" apply -f argocd/boutique-monitoring.yaml
# UI sync manuale senza prune; poi verifica
kubectl --context "$K" get applications -n argocd
kubectl --context "$K" get pods -n monitoring
kubectl --context "$K" get namespace monitoring -o jsonpath='{.metadata.annotations.argocd\.argoproj\.io/sync-options}{"\n"}'
# modifica policy Monitoring
kubectl --context "$K" apply -f argocd/boutique-monitoring.yaml --dry-run=server
kubectl --context "$K" apply -f argocd/boutique-monitoring.yaml
for ENV in dev prod monitoring; do
  kubectl --context "$K" get application "boutique-$ENV" -n argocd -o jsonpath='{.spec.syncPolicy}{"\n"}'
done
# aggiunta path argocd/** al trigger CI
git add argocd/boutique-{dev,prod,monitoring}.yaml .github/workflows/challenge-ci.yaml
git diff --cached --check
git diff --cached --stat
git commit -m "feat: enable automated GitOps delivery across DEV PROD and monitoring"
git push origin challenge/l2
git push origin b82ca129:refs/heads/gitops/release
git ls-remote --heads origin challenge/l2 gitops/release
kubectl --context "$K" get applications -n argocd -o custom-columns='APP:.metadata.name,REVISION:.status.sync.revision,SYNC:.status.sync.status,HEALTH:.status.health.status'
kubectl --context "$K" get pods -A
docker stats --no-stream
for ENV in dev prod; do
  curl -fsS "http://$ENV.boutique.localhost:8080/" | grep -F 'class="h-free-shipping"'
  kubectl --context "$K" exec -n "$ENV" deployment/redis-cart -- redis-cli PING
  kubectl --context "$K" exec -n "$ENV" deployment/redis-cart -- sh -c 'REDISCLI_AUTH="$REDIS_PASSWORD" redis-cli PING'
done
```

Finale: tutti 42 pod Ready, frontend DEV/PROD messaggi corretti, NOAUTH/PONG in entrambi, branch allineati al commit b82ca129. Le Application risultano Synced, con revisioni lette in tempi differenti durante il polling; PROD già alla nuova revisione nell'ultima tabella. Verifica conclusiva generale riportata dall'operatore («Funziona tutto»); checkout, target Prometheus e git status finale non hanno output separati nella conversazione. Nessuna reinstallazione integrale da clone pulito. Per dettagli e fonti: [GitOps](09-gitops.md).
