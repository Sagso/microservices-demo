# Challenge tecnica L2 — Online Boutique

**Elia Renza · 15 dicembre 2026 · Branch `challenge/l2`**
**Stato:** implementazione e test funzionali completati nel laboratorio; GitOps automatico attivo in DEV, PROD e Monitoring. Krateo: assessment progettuale, non installato. Procedura di reinstallazione integrale non ancora collaudata.

## Obiettivo e scelta dell'applicazione

La soluzione rende esercibile su Kubernetes una applicazione e-commerce cloud-native esistente, separando gli ambienti DEV e PROD e integrando build, test, configurazione, sicurezza minima, osservabilità e procedure operative. Online Boutique è la scelta suggerita nella traccia: offre servizi poliglotti, chiamate gRPC, un frontend HTTP, Redis, manifest già disponibili e un generatore di traffico. Consente quindi di concentrarsi su analisi e operatività L2 anziché sviluppare un nuovo dominio applicativo. Pagamento, spedizione ed email sono simulati; non si tratta di un e-commerce reale.

- Upstream: https://github.com/GoogleCloudPlatform/microservices-demo
- Fork: https://github.com/Sagso/microservices-demo/tree/challenge/l2
- Workflow: `.github/workflows/challenge-ci.yaml`
- Immagine frontend finale: `ghcr.io/sagso/microservices-demo/frontend@sha256:f2e95172da451257988855436b03e7d8b1a389f7207941bd08497f7732fa77a0`
- Branch di rilascio: `gitops/release`; commit finale implementativo `b82ca12944aa6f65dc609fcb25e06713b3a2979a`. La CI esegue test/rendering a ogni modifica rilevante e build condizionale; il deploy viene riconciliato da Argo CD dopo promozione manuale.

## Documentazione

| Documento | Contenuto |
|---|---|
| [Architettura](challenge-docs/01-architettura.md) | Componenti, protocolli, dipendenze, diagrammi, ambienti |
| [Implementazione](challenge-docs/02-implementazione.md) | Docker, Kustomize, Ingress, config, sicurezza, pipeline |
| [Osservabilità](challenge-docs/03-observability.md) | Instrumentation Go, Prometheus, query, evidenze |
| [Runbook](challenge-docs/04-runbook.md) | Diagnosi, failure, rollback, incidenti reali |
| [Assessment Krateo](challenge-docs/05-krateo.md) | Golden path, blueprint, governance, rischi |
| [Uso dell'AI](challenge-docs/06-ai.md) | Casi, output, correzioni, validazione |
| [Demo e requisiti](challenge-docs/07-demo.md) | Sequenza dimostrativa e matrice di copertura |
| [GitOps e Argo CD](challenge-docs/09-gitops.md) | Migrazione, bootstrap, adozione, auto sync, pruning, self healing, rollback e limiti |
| [Registro comandi](challenge-docs/08-registro-comandi.md) | Comandi storici ricostruiti, risultati e limiti |

## Prerequisiti

Shell Bash (laboratorio WSL2), Docker operativo con container Linux amd64, Git, kubectl con Kustomize, kind, Helm 3, OpenSSL, curl. Accesso internet a GitHub, GHCR e registry upstream. La macchina di prova disponeva di 8 CPU e circa 7,7 GiB allocabili nel nodo kind; non sono requisiti minimi certificati. Go non deve essere installato sul PC: viene eseguito in Docker o CI. Usare un cluster dedicato e verificare sempre il contesto. I nomi DEV e PROD indicano ambienti logici di laboratorio, non un sistema produttivo reale.

## Avvio da un clone pulito

I comandi seguenti costituiscono la procedura ricostruita a partire dalle operazioni validate separatamente. Non è stata eseguita una reinstallazione integrale da clone pulito: le operazioni componenti sono state testate, il bootstrap in sequenza è una procedura ricostruita. Eseguire dalla root del fork.

```bash
git clone --branch challenge/l2 https://github.com/Sagso/microservices-demo.git
cd microservices-demo
docker info
kind create cluster --name ob-challenge
kubectl --context kind-ob-challenge get nodes
# Verificare versione e architettura; nel lab Kubernetes v1.37.0, linux/amd64.
```

Se il cluster esiste già, non ricrearlo. Creare le credenziali locali una sola volta, senza stamparle o committarle; la generazione di una nuova password su un ambiente già attivo comporta rotazione e possibile disservizio temporaneo.

```bash
for ENV in dev prod; do
  FILE="kustomize/overlays/$ENV/redis-secret.env"
  if [ ! -e "$FILE" ]; then
    (umask 077; printf 'REDIS_PASSWORD=%s\n' "$(openssl rand -hex 32)" > "$FILE")
  fi
  git check-ignore -v "$FILE"
done
git ls-files -- 'kustomize/overlays/*/redis-secret.env'
```

L'ultimo comando deve essere vuoto. Su filesystem Windows montato in WSL, controllare anche ACL/permessi effettivi: `umask` da sola può non essere sufficiente.

### Ingress Controller

```bash
helm repo add traefik https://traefik.github.io/charts
helm repo update
helm upgrade --install traefik traefik/traefik \
  --version 43.1.0 --kube-context kind-ob-challenge \
  --namespace traefik --create-namespace \
  --set service.spec.type=ClusterIP \
  --set ingressClass.enabled=true \
  --set ingressClass.isDefaultClass=false \
  --set providers.kubernetesIngress.enabled=true
kubectl --context kind-ob-challenge get pods,svc -n traefik
kubectl --context kind-ob-challenge get ingressclass
```

Chart 43.1.0, applicazione Traefik v3.8.0 osservati nel laboratorio; il pin esplicito è aggiunto per riproducibilità.

### Test applicativi e build locale

```bash
docker run --rm -e GOTOOLCHAIN=auto \
  -v "$PWD/src/frontend:/src" -w /src golang:1.27.0-alpine \
  sh -ec 'go test -v ./...'
docker build -t online-boutique/frontend:demo \
  -f src/frontend/Dockerfile src/frontend/
kind load docker-image online-boutique/frontend:demo --name ob-challenge
```

La build locale è dimostrativa. Gli overlay finali utilizzano il digest pubblico prodotto dalla CI e non richiedono `kind load`. Per usare la build locale in un test isolato, impostare `newName` e `newTag` nell'overlay di un cluster separato, rimuovendo `digest`. Non promuovere un tag locale sul branch di rilascio; Argo CD gestisce il laboratorio attuale.

### Deploy GitOps (stato finale)

Argo CD v3.6.6 è installato da manifest remoto fissato a versione in `kustomize/argocd`. Le Application sono dichiarate in `argocd/` e monitorano `gitops/release`. Nel bootstrap di un cluster nuovo, predisporre prima i Namespace e i Secret con nome stabile (non sono più generati da Kustomize). Usare `set -e` in una shell dedicata oppure interrompersi al primo errore; non rigenerare credenziali su cluster già attivo.

```bash
K=kind-ob-challenge
kubectl --context "$K" apply -f kustomize/overlays/dev/namespace.yaml
kubectl --context "$K" apply -f kustomize/overlays/prod/namespace.yaml
kubectl --context "$K" apply -f kustomize/monitoring/namespace.yaml
for ENV in dev prod; do
  kubectl --context "$K" create secret generic redis-credentials -n "$ENV" \
    --from-env-file="kustomize/overlays/$ENV/redis-secret.env" || break
done
kubectl --context "$K" get secrets -n dev
kubectl --context "$K" get secrets -n prod
```

Su un cluster già inizializzato non ricreare i Secret; verificare la configurazione esistente. Per un clone pulito i manifest DEV/PROD devono renderizzare anche prima di creare i file locali; le credenziali sono necessarie a runtime, non al rendering.

```bash
for ENV in dev prod; do
  kubectl kustomize "kustomize/overlays/$ENV" > /dev/null || break
done
kubectl kustomize kustomize/monitoring > /dev/null
kubectl kustomize kustomize/argocd > /dev/null
kubectl --context "$K" apply --server-side -k kustomize/argocd
for CRD in applications applicationsets appprojects; do
  kubectl --context "$K" wait --for=condition=Established \
    "crd/$CRD.argoproj.io" --timeout=120s || break
done
kubectl --context "$K" get pods -n argocd
```

Verificare che tutti e sette i pod Argo CD siano Ready prima di proseguire. Applicare prima il progetto, poi le Application (bootstrap manuale; il controller gestisce le risorse target, non se stesso né i manifest `argocd/*.yaml`). Verificare che `gitops/release` esista e punti al commit desiderato; se il fork non è pubblico serve configurare le credenziali repository in Argo CD, fuori da Git.

```bash
git ls-remote --heads origin challenge/l2 gitops/release
kubectl --context "$K" apply -f argocd/project.yaml --dry-run=server
kubectl --context "$K" apply -f argocd/project.yaml
for APP in dev prod monitoring; do
  kubectl --context "$K" apply -f "argocd/boutique-$APP.yaml" --dry-run=server || break
  kubectl --context "$K" apply -f "argocd/boutique-$APP.yaml" || break
done
kubectl --context "$K" get applications -n argocd -w
```

Interrompere il watch con Ctrl-C quando Synced; DEV/PROD possono rimanere Progressing a causa dell'Ingress Status locale. Non usare l'health complessivo come unico smoke test. Controllare i pod Ready e i Deployment; i primi pull possono essere lunghi. La pipeline valida anche la configurazione Prometheus con `promtool`:

```bash
docker run --rm --entrypoint /bin/promtool \
  -v "$PWD/kustomize/monitoring/prometheus.yml:/tmp/prometheus.yml:ro" \
  prom/prometheus:v3.17.0 check config /tmp/prometheus.yml
kubectl --context "$K" get pods -A
kubectl --context "$K" get applications -n argocd \
  -o custom-columns='APP:.metadata.name,REVISION:.status.sync.revision,SYNC:.status.sync.status,HEALTH:.status.health.status'
```

Per le modifiche successive: commit su `challenge/l2`, CI verde, promozione esplicita con `git push origin SHA_VALIDATO:refs/heads/gitops/release` (sostituire lo SHA, mai forzare). Argo CD rileva il commit e riconcilia. Un aggiornamento solo a `argocd/*.yaml` non è autoapplicato dal motore: dopo validazione applicare esplicitamente il relativo manifest di bootstrap. Non eseguire `kubectl apply -k` sugli overlay già gestiti da Argo CD. Per una ripetizione storica senza GitOps utilizzare un cluster separato e leggere il registro.

### Accesso e smoke test

In terminali separati:

```bash
kubectl --context kind-ob-challenge port-forward -n traefik svc/traefik 8080:80
```

```bash
kubectl --context kind-ob-challenge port-forward -n monitoring svc/prometheus 9090:9090
```

- DEV: http://dev.boutique.localhost:8080/ — messaggio Development Environment.
- PROD: http://prod.boutique.localhost:8080/ — messaggio Production Environment.
- Prometheus: http://localhost:9090/targets e http://localhost:9090/query.
- Argo CD: `kubectl --context kind-ob-challenge port-forward -n argocd svc/argocd-server 8083:443`, poi https://localhost:8083. Utente admin iniziale; recuperare la password dal Secret `argocd-initial-admin-secret` solo in locale, non stamparla in documentazione. Certificato locale autofirmato. Se una porta locale è occupata, scegliere una porta alternativa e adeguare gli URL.

```bash
for HOST in dev.boutique.localhost prod.boutique.localhost test.boutique.localhost; do
  curl -sS -o /dev/null -w '%{http_code}\n' -H "Host: $HOST" http://127.0.0.1:8080/
done
```

Attesi 200, 200, 404 (verificati nella fase Ingress). Navigare catalogo, aggiungere/rimuovere un articolo, verificare separazione dei carrelli, completare checkout con dati di test. Non inserire dati di pagamento reali. Il 15 dicembre sono stati verificati i messaggi DEV/PROD, Redis NOAUTH/PONG, tutti i 42 pod Ready e il funzionamento finale degli ambienti. La conferma finale dei checkout e dei target è riportata dal candidato; non è disponibile un log separato per ogni ultima verifica.

Query PromQL: `sum by (job) (up)` deve mostrare DEV=1 e PROD=2; `sum by (job, instance) (frontend_http_requests_total)` mostra i contatori delle repliche che hanno ricevuto traffico. Per dettagli e rollback vedere il runbook.

## Confini della soluzione

Singolo cluster/nodo, separazione logica via namespace, assenza di TLS applicativo e NetworkPolicy dedicate ai workload, Redis e Prometheus effimeri, immagini upstream non tutte fissate a digest, GitOps automatico dopo promozione manuale su branch comune, senza gate PROD indipendente o branch protection verificata. Ingress DEV/PROD in Progressing per status vuoto con Traefik ClusterIP locale, HTTP funzionante; non si falsificano gli health check. Secret stabili predisposti fuori da Git; rotazione coordinata non testata. Le Application e Argo CD sono bootstrap manuale, non self-managed. Krateo è assessment con blueprint non eseguito. Consultare il runbook per i limiti e le prove.
