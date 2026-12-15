# 04 — Runbook operativo L2

## Principi

Prima di operare: identificare ambiente, impatto, modifiche recenti e finestra UTC; verificare contesto Kubernetes. Raccogliere evidenze prima di riavviare o modificare. Non applicare procedure di failure injection a sistemi reali. Comandi scritti per il laboratorio. `kubectl` può abbreviare il contesto con `K='kind-ob-challenge'` e `kubectl --context "$K"`; i blocchi sotto usano tale variabile.

```bash
K=kind-ob-challenge
kubectl --context "$K" get nodes
kubectl --context "$K" get pods -A
kubectl --context "$K" get deploy,rs,svc,ingress -n dev
kubectl --context "$K" get events -n dev --sort-by=.lastTimestamp
```

## Triage per sintomo

| Sintomo | Verifiche | Azione ragionata |
|---|---|---|
| Pending | describe pod; eventi; richieste risorse; scheduling | Risolvere vincolo reale, non eliminare risorse a caso |
| ImagePullBackOff | describe pod, tag/digest, auth registry, rete | Ripristinare digest valido o correggere accesso |
| CrashLoopBackOff | logs --previous, describe, lastState e probe | Distinguere crash, OOM, probe kill e dipendenze |
| Pod Running ma NotReady | readiness, endpoint, dipendenze | Non aumentare indiscriminatamente timeout |
| HTTP 404 | Host, ingressClass, regola Ingress | Verificare che Traefik abbia la route |
| HTTP 5xx | metriche, request ID, errori gRPC e dipendenze | Isolare causa applicativa vs infrastruttura |
| Redis NOAUTH | riferimenti Secret, auth senza stampare password | Coordinare cart/Redis e rollout |
| Target Prometheus DOWN | endpoint, DNS, HTTP 9090, logs Prometheus | Correggere selector, listener, rete o config |
| Serie PromQL assente | target up, presenza traffico, range, label | Generare traffico, attendere campioni |

```bash
kubectl --context "$K" describe pod -n dev POD_NAME
kubectl --context "$K" logs -n dev POD_NAME --previous --tail=100
kubectl --context "$K" get pods -n dev -o wide --show-labels
kubectl --context "$K" get svc -n dev
kubectl --context "$K" get endpointslices -n dev
kubectl --context "$K" get configmap -n dev
kubectl --context "$K" get secret -n dev  # solo metadati
kubectl --context "$K" get ingress -A
```

Sostituire POD_NAME con un nome reale. Per l'immagine usare `get pods -o custom-columns` con IMAGE_ID; per le probe vedere manifest o describe. Per risorse reali `kubectl top` richiede Metrics Server, non installato nella challenge: richieste/limiti del nodo non sono consumo effettivo.

## Caso A — CrashLoopBackOff dopo restart cluster (10–13 dicembre)

**Sintomo:** emailservice e recommendationservice in CrashLoopBackOff in prova, dev e prod dopo stop/start Docker/kind. `describe` mostra timeout gRPC, inizialmente 1s, readiness/liveness fallite, eventi Killing e BackOff; exit code 137 con reason Error, non OOMKilled esplicito. Recommendation logs mostrano avvio server 8080; email previous logs vuoti. SandboxChanged e restart osservati. La differenza fra due timestamp di log non misura l'intera fase di bootstrap.

**Ipotesi:** startup lento o server temporaneamente non pronto, possibile contesa del nodo durante riavvio simultaneo; CPU/memoria non misurate. Nodo Ready senza MemoryPressure/DiskPressure/PIDPressure; 8 CPU, allocatable 8048848Ki RAM, 46 pod iniziali. Requests 5460m (68%), limits 8175m (102%); memoria requests 4202Mi (53%), limits 7582Mi (96%). Sono configurazioni, non saturazione misurata. Test TCP durante il crash restituiva Connection refused, non sufficiente per attribuire il problema alla rete. Eliminazione namespace prova e restart dei due Deployment DEV non hanno risolto.

```bash
kubectl --context "$K" get pods -A -o wide | grep -E 'emailservice|recommendationservice'
kubectl --context "$K" describe node ob-challenge-control-plane
kubectl --context "$K" get pods -n dev -l 'app in (emailservice,recommendationservice)' \
  -o custom-columns='POD:.metadata.name,REASON:.status.containerStatuses[*].lastState.terminated.reason,EXIT_CODE:.status.containerStatuses[*].lastState.terminated.exitCode'
kubectl --context "$K" rollout restart deployment/emailservice deployment/recommendationservice -n dev
```

**Mitigazione progressiva:** aumentato timeout readiness/liveness a 5s recommendationservice, miglioramento. Email a 5s non sufficiente; il candidato ha provato 10s con successo. Consolidato nei manifest e applicato a dev/prod. Dopo un ulteriore cold start, ricomparsa crash; aggiunta startupProbe gRPC 8080, periodSeconds 10, failureThreshold 12, timeout inizialmente 5s recommendation e 10s email. Readiness/liveness mantenute. Il candidato ha successivamente riferito timeout portati tutti a 10s: controllare il valore finale effettivo con `git show` prima della consegna. Non sono stati aumentati CPU/RAM. La finestra nominale della startupProbe è circa 120s, non un tempo garantito esatto.

Esempio del patch sperimentale, NON necessario sullo stato finale:

```bash
kubectl --context "$K" patch deployment recommendationservice -n dev --type=strategic \
  -p '{"spec":{"template":{"spec":{"containers":[{"name":"server","readinessProbe":{"timeoutSeconds":5},"livenessProbe":{"timeoutSeconds":5}}]}}}}'
```

**Verifica:** dry-run e apply overlay, pod nuovi Ready senza restart iniziali. Test `docker stop ob-challenge-control-plane` / `docker start ob-challenge-control-plane` (solo lab): dopo circa 78s tutti i 34 pod presenti all'epoca Ready, quattro pod target con un restart dovuto al riavvio; dopo 3m23s nessun incremento. L'evidenza supporta l'efficacia della mitigazione nel test; non prova una causa primaria univoca né elimina la possibilità di regressioni. Il restart del nodo non ricrea necessariamente gli oggetti pod, perciò AGE non equivale all'uptime del container.

**Escalation:** se ricompare, raccogliere timestamp e previous logs, eventi e reason, misurare uso CPU/memoria e throttling (stack metriche adeguato), valutare readiness delle dipendenze e tempo startup prima di cambiare altri parametri.

## Caso B — Failure injection e rollback (14 dicembre)

**Caso storico, antecedente ad Argo CD; non ripetere questi comandi imperativi sul cluster GitOps attivo senza sospendere la riconciliazione.** Eseguito in DEV, con immagine pre-instrumentation `sha256:84599558d6cd1f73997992e62e4c0e5351a1da50dcfdca442d5a3a69f964f035`. Revisione iniziale 5, frontend 1 replica, RollingUpdate maxSurge 25% (1 arrotondato per eccesso), maxUnavailable 25% (0 arrotondato per difetto). ReplicaSet attivo `frontend-754696c7c`.

```bash
kubectl --context "$K" rollout history deployment/frontend -n dev
kubectl --context "$K" get rs -n dev -l app=frontend
kubectl --context "$K" get deployment frontend -n dev -o jsonpath='{.spec.strategy}{"\n"}'
kubectl --context "$K" set image deployment/frontend \
  server=ghcr.io/sagso/microservices-demo/frontend:invalid-rollback-test -n dev
kubectl --context "$K" get pods -n dev -l app=frontend -w
```

Interrompere watch con Ctrl-C. Revisione 6, nuovo pod `frontend-569f985f68-tdth5`, ErrImagePull → ImagePullBackOff; describe indica NotFound, tag non disponibile. Container ID assente e restart 0: il container non è partito. Vecchio pod `frontend-754696c7c-fkmb6` rimasto Ready. EndpointSlice con vecchio true, nuovo false. Curl Traefik HTTP 200 durante il failure, prova puntuale di servizio disponibile, non garanzia di zero downtime.

```bash
kubectl --context "$K" get endpointslices -n dev -l kubernetes.io/service-name=frontend \
  -o custom-columns='NAME:.metadata.name,PODS:.endpoints[*].targetRef.name,READY:.endpoints[*].conditions.ready'
kubectl --context "$K" rollout undo deployment/frontend -n dev --to-revision=5
kubectl --context "$K" rollout status deployment/frontend -n dev --timeout=120s
kubectl --context "$K" rollout history deployment/frontend -n dev
kubectl --context "$K" apply -k kustomize/overlays/dev
```

**Esito:** rollback riuscito, ReplicaSet originale riutilizzato, nuova revisione 7, digest ripristinato, tutti 12 pod DEV Ready. Il comando apply dopo undo mostra frontend unchanged perché Git conteneva il digest corretto. Kubernetes avvisa che last-applied-configuration non viene aggiornata da undo; occorre riallineare stato dichiarativo e live. PROD non modificato. La revisione 5 è storica: non riusarla oggi senza verificare history.

### Ripetizione sicura nella demo

Nel laboratorio finale, preferire una failure injection dichiarativa in DEV: commit di un tag inesistente (rimuovere `digest` se si usa `newTag`), CI verde, promozione, describe e verifica vecchio pod Ready; poi `git revert` del commit, CI e promozione. Questa variante di failure injection GitOps è proposta, non eseguita; il caso storico è stato realmente verificato prima di Argo CD. Per la demo più sicura mostrare le evidenze del caso B e ripetere il cambio ConfigMap/rollback realmente provato il 15 dicembre (vedere il test GitOps in 09-gitops.md). Evitare `rollout undo` con selfHeal attivo, perché Git prevale. Nessun rollback ripristina automaticamente dati Redis, Secret o storage.

## Caso C — HTTP 500 individuato da Prometheus (14 dicembre)

**Detection:** Counter raccolto mostra 3361 status 200, 730 status 302, 1 status 500; 4092 richieste totali. Tasso cumulativo 5xx circa 0,024%. Ricerca del log HTTP 500 del frontend e correlazione tramite Request ID (omesso qui per minimizzazione); session ID e timestamp correlano PlaceOrder in checkoutservice. Il 500 è avvenuto alle 21:25:49 UTC, richiesta POST `/cart/checkout`, 14ms. Il campione era già incluso nel contatore prima dell'avvio di Prometheus, che ha raccolto il valore cumulativo successivamente. Non è stato emesso un alert automatico.

```bash
kubectl --context "$K" logs -n dev deployment/frontend \
  | grep -E '"http.resp.status"[[:space:]]*:[[:space:]]*500'
# Usare l'ID effettivamente restituito dal log
kubectl --context "$K" logs -n dev deployment/frontend | grep -F 'REQUEST_ID'
kubectl --context "$K" logs -n dev deployment/checkoutservice \
  --since-time=2026-12-14T21:25:40Z | grep '2026-12-14T21:25:'
```

Evidenza frontend (messaggio, senza identificativi personali):

```text
failed to complete the order: rpc error: code = Internal desc = failed to charge card:
could not charge the card: rpc error: code = Code(400) desc =
Sorry, we cannot process visa_electron credit cards. Only VISA or MasterCard is accepted.
```

| UTC | Evento |
|---|---|
| 21:25:49.790 | request started / placing order |
| 21:25:49.791 | PlaceOrder nel checkoutservice, stessa sessione |
| 21:25:49.804 | Errore di pagamento nel frontend |
| 21:25:49.805 | HTTP 500 |
| 21:25:51.869 | Pagamento altro ordine riuscito |
| 21:25:51.872 | Conferma email altro ordine |

**Causa documentata:** rifiuto della carta simulata Visa Electron dal paymentservice, propagato tramite checkoutservice come Internal e frontend HTTP 500. Non abbiamo consultato direttamente il log paymentservice per questo evento, ma il messaggio RPC e il successivo ordine riuscito supportano la diagnosi. Non è emersa indisponibilità generalizzata. Possibile miglioramento: mappare errori di validazione business a codice 4xx coerente invece di 500, senza alterare la logica di pagamento nella challenge. Nessuna modifica o restart necessari; promozione autorizzata dopo verifica delle metriche e del rollout. Non confondere gRPC Code(400) riportato nel log con uno status HTTP standard: è un valore non canonico gRPC riportato dalla catena applicativa.

## Altri controlli operativi

### Redis, Secret e RBAC

```bash
for ENV in dev prod; do
  kubectl --context "$K" exec -n "$ENV" deployment/redis-cart -- redis-cli PING
  kubectl --context "$K" exec -n "$ENV" deployment/redis-cart -- sh -c 'REDISCLI_AUTH="$REDIS_PASSWORD" redis-cli PING'
  kubectl --context "$K" auth can-i get secrets --as="system:serviceaccount:$ENV:redis-cart" -n "$ENV"
done
kubectl --context "$K" get pods -n dev -o custom-columns='POD:.metadata.name,SA:.spec.serviceAccountName,AUTOMOUNT:.spec.automountServiceAccountToken,VOLUMES:.spec.volumes[*].name'
```

Attesi NOAUTH, PONG, no; nessun volume kube-api-access nei pod applicativi. Non stampare `env`, Secret YAML o REDIS_ADDR in log condivisi. Rotazione password: predisporre Secret nuovo, pianificare stop traffico, aggiornare Redis e cartservice in modo coordinato, verificare AUTH e cart; questa procedura non è stata collaudata.

### Prometheus

```bash
kubectl --context "$K" get pods,svc,configmap -n monitoring
kubectl --context "$K" logs -n monitoring deployment/prometheus --tail=40
kubectl --context "$K" get endpointslices -n prod -l kubernetes.io/service-name=frontend-metrics
kubectl --context "$K" run metrics-test -n dev --image=busybox:1.36 --restart=Never -it --rm -- sh
```

Nel pod: `nslookup frontend-metrics.dev.svc.cluster.local`; `wget -qO- http://frontend-metrics.dev.svc.cluster.local:9090/metrics`; `exit`. In PROD DNS deve restituire due IP Ready; per verificare ogni replica interrogare singolarmente gli IP (non fissarli in config). Port-forward deployment/frontend 9091:9090 per test puntuale; Service Prometheus 9090:9090 per UI. `up=0` indica scrape fallito, mentre assenza serie può anche indicare target non scoperto. Verificare entrambi i job e count target.

### GitOps — triage e rollback

```bash
K=kind-ob-challenge
git ls-remote --heads origin challenge/l2 gitops/release
kubectl --context "$K" get applications -n argocd \
  -o custom-columns='APP:.metadata.name,REVISION:.status.sync.revision,SYNC:.status.sync.status,HEALTH:.status.health.status'
kubectl --context "$K" get application boutique-dev -n argocd \
  -o jsonpath='{.status.operationState.phase}{"\n"}{.status.operationState.message}{"\n"}'
kubectl --context "$K" get application boutique-dev -n argocd \
  -o jsonpath='{range .status.resources[?(@.requiresPruning==true)]}{.kind}{"\t"}{.namespace}{"\t"}{.name}{"\n"}{end}'
kubectl --context "$K" rollout status deployment/frontend -n dev --timeout=120s
```

Se ComparisonError: controllare repo/path/revision e log repo-server, render locale senza Secret. Se OutOfSync: controllare DIFF, tracking, SyncPolicy, operation e risorse da eliminare. Se Synced ma Progressing: identificare risorsa responsabile e distinguere health da accessibilità. Se revisione vecchia: verificare remoto e attendere riconciliazione, senza forzare rollout. Se richiesta HTTP mostra configurazione vecchia: verificare ConfigMap referenziata, pod Ready, EndpointSlice e rollout; una richiesta durante rolling update può raggiungere il vecchio pod. Rollback dichiarativo: `git revert SHA_DEL_COMMIT`, push su sviluppo, CI verde, promuovere SHA del revert. Non forzare push o eseguire rollback imperativo con auto sync attivo. Vedere [GitOps](09-gitops.md) per il test del 15 dicembre.

### Pulizia (solo lab, distruttiva)

Non necessaria prima della demo. `kind delete cluster --name ob-challenge` rimuove tutto il cluster, inclusi dati Redis/Prometheus. Richiede decisione esplicita, backup eventuali evidenze e chiusura port-forward. I file segreti locali restano sul disco e vanno gestiti separatamente.
