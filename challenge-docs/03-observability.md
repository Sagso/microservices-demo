# 03 — Observability: logging, health check e metriche

## Analisi iniziale

Il 14 dicembre sono stati analizzati i log del frontend, checkoutservice e recommendationservice. Il frontend aveva già logging JSON con timestamp, severity, `http.req.id`, session, `http.req.method`, `http.req.path`, `http.resp.status`, `http.resp.took_ms`, `http.resp.bytes` e messaggio. Il checkoutservice registra eventi PlaceOrder, pagamento ed email; recommendationservice registra ListRecommendations con timestamp numerico. I formati non sono totalmente uniformi e alcune righe sono testuali. Non è stato aggiunto un aggregatore dei log.

La ricerca nel sorgente non ha individuato instrumentation Prometheus; i componenti opzionali Google Cloud Operations documentavano tracing e raccolta tramite collector, ma il README riportava che il supporto applicativo delle metriche era ancora incompleto. `initStats` del frontend conteneva un TODO. Si è scelto di aggiungere metriche native nel frontend, senza dipendenze cloud. Il tracing upstream non è stato configurato o validato nel laboratorio.

## Health check

Il frontend espone `/_healthz` su 8080 e le probe HTTP upstream lo interrogano con header Cookie. La maggior parte dei backend usa probe gRPC; Redis usa TCP, che attesta la porta aperta ma non l'autenticazione. Loadgenerator ha un init container che verifica HTTP 200 del frontend; non si afferma che ogni workload abbia tutte e tre le probe. Emailservice e recommendationservice sono stati adattati per startup lenti (vedi runbook). StartupProbe sospende readiness/liveness fino al successo; readiness controlla l'idoneità al traffico; liveness può riavviare il container. Le probe non sono un test end-to-end delle dipendenze.

## Instrumentation Go

Modifiche a sei file, commit `f96929a`:

| File | Intervento |
|---|---|
| `metrics.go` | Registry dedicato, CounterVec, Histogram, listener HTTP 9090 |
| `middleware.go` | Invocazione `recordHTTPMetrics(r, rr.status, time.Since(start))` dopo l'handler |
| `main.go` | Avvio `startMetricsServer(log)` prima di `http.ListenAndServe` |
| `metrics_test.go` | Test simulazione HTTP 201 e esposizione metriche |
| `go.mod` | Dipendenza diretta `github.com/prometheus/client_golang v1.23.2` |
| `go.sum` | Checksum aggiornati da `go mod tidy` |

Il `responseRecorder` originale intercetta WriteHeader e Write, registra status e byte; il middleware inizializza `start := time.Now()`, assegna un UUID alla richiesta e registra log di inizio/fine. Il nuovo metodo aggiorna le metriche dopo il normale ritorno dell'handler. Le richieste con path che termina in `/_healthz` vengono escluse; status 0 viene normalizzato a HTTP 200. I contatori sono per processo, non condivisi tra repliche e si azzerano al restart. Il contatore non include richieste che non attraversano o non completano normalmente il middleware (ad es. panic). Statici e redirect sono inclusi. Nessun label con URL, session ID, request ID o dati utente: cardinalità contenuta. Un registry dedicato limita l'esposizione alle metriche registrate. Il nuovo server usa `net.Listen` su `:9090`, `promhttp.HandlerFor`, `ReadHeaderTimeout: 5s`; se il bind iniziale fallisce il main termina. Non c'è un endpoint di alert o autenticazione dedicato.

```go
// Estratto concettualmente identico all'integrazione nel middleware:
lh.next.ServeHTTP(rr, r)
recordHTTPMetrics(r, rr.status, time.Since(start))
```

| Metrica | Tipo | Significato |
|---|---|---|
| `frontend_http_requests_total{status="200"}` | CounterVec | Richieste completate per codice HTTP |
| `frontend_http_request_duration_seconds_bucket{le="0.1"}` | Histogram | Numero cumulativo entro una soglia di latenza |
| `frontend_http_request_duration_seconds_sum` | Histogram | Somma delle durate osservate |
| `frontend_http_request_duration_seconds_count` | Histogram | Numero di osservazioni |

Buckets predefiniti Prometheus: 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10 secondi e +Inf. Le label dell'istanza e del job sono aggiunte dallo scraper. I bucket sono cumulativi: non sommarli per ottenere il numero di richieste. P95 è una stima per interpolazione, non un valore esatto per richiesta.

Il test usa `httptest`, esegue un `logHandler` con handler che restituisce 201, confronta Counter prima/dopo, verifica HTTP 200 dall'handler Prometheus e presenza dei nomi delle metriche. Non dimostra da solo avvio del listener, incremento Histogram o esclusione delle probe; questi aspetti sono osservati o previsti dal codice e possono essere coperti da test ulteriori. Il primo codice del test suggerito dall'AI conteneva `prometheus.HandlerOpts{}` errato: sostituito con `promhttp.HandlerOpts{}` e rimosso import inutilizzato prima della compilazione.

```bash
docker run --rm -e GOTOOLCHAIN=auto \
  -v "$PWD/src/frontend:/src" -w /src golang:1.27.0-alpine \
  sh -ec 'go get github.com/prometheus/client_golang@v1.23.2; go mod tidy; gofmt -w metrics.go metrics_test.go middleware.go main.go; go test -v ./...'
```

Esito effettivo: TestFrontendMetrics PASS, package frontend 0.284s, money 0.031s, validator PASS. Nessuna dipendenza diretta preesistente cambiata; 1 diretta + 8 indirette aggiunte. `go mod tidy` ha rimosso checksum non necessari. CI #4 ha poi ripetuto i test e pubblicato il digest finale. Rollout DEV riuscito, log `Starting metrics server on port 9090` e 12/12 pod Ready. La prima lettura `/metrics` mostrava 230 richieste (189 HTTP 200, 41 HTTP 302), sum 7.978738564 s, latenza media 34,69 ms; 224/230 entro 100 ms.

## Headless Service e DNS discovery

`kustomize/base/frontend-metrics.yaml` (aggiunto alle resources della base) crea un Service per ambiente:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: frontend-metrics
spec:
  clusterIP: None
  selector:
    app: frontend
  ports:
    - name: metrics
      port: 9090
      targetPort: 9090
      protocol: TCP
```

Il Service non riceve, aggrega o conserva metriche. Il selector associa i pod; CoreDNS risponde con IP dei singoli endpoint Ready. Prometheus risolve i record A tramite `dns_sd_configs`, poi contatta direttamente gli IP alla porta 9090. Un ClusterIP usato come unico target potrebbe alternare repliche con contatori indipendenti e produrre serie incoerenti. DNS discovery non richiede token API. Un ServiceMonitor/Operator non è necessario in questo lab. L'endpoint non è instradato dall'Ingress pubblico, ma è raggiungibile internamente: non è isolamento di rete.

```mermaid
sequenceDiagram
  participant F as Frontend Go
  participant P as Prometheus
  participant D as CoreDNS
  participant S as TSDB
  participant U as Operatore
  F->>F: HTTP business request, Inc e Observe
  P->>D: Query A frontend-metrics.dev/prod.svc.cluster.local
  D-->>P: IP dei pod Ready
  loop ogni 15 secondi
    P->>F: GET podIP:9090/metrics
    F-->>P: Counter e Histogram
    P->>S: Campioni con timestamp e label
  end
  U->>P: Query PromQL
  P->>S: Lettura serie
  P-->>U: Tabella o grafico
```

[Versione statica del diagramma](diagrams/03-observability-4.svg)

Validazione DEV: EndpointSlice `frontend-metrics-gsbcm` porta 9090 e IP 10.244.0.31, identico al pod. BusyBox `nslookup` tramite 10.96.0.10 restituisce quell'IP; `wget` interno espone 1.583 osservazioni, 1.308 status 200 e 275 status 302, sum 48.031412688 s (30,34 ms medi). Pod temporaneo eliminato. PROD dopo promozione: EndpointSlice `frontend-metrics-99g68`, IP 10.244.0.34 e .35. Gli IP sono evidenze storiche, non vanno fissati nella configurazione.

## Prometheus in namespace monitoring

Kustomize separato: Namespace, ServiceAccount, ConfigMap generata, Deployment e Service. Versione `prom/prometheus:v3.17.0` verificata tramite pull e log; digest di pull osservato `sha256:a6f2ddb4d32d78318cb4b13444db5bc15121785be19b74599ae1067a9a20761c`. Non ancora fissato nel manifest. Unica replica, requests CPU 100m/memoria 128Mi, limits 500m/512Mi, HTTP :9090, startup `/-/ready` period5 timeout5 failure24, readiness `/-/ready` period10 timeout5, liveness `/-/healthy` period10 timeout5. SA senza token; SecurityContext restrittivo. ConfigMap montata read-only in `/etc/prometheus`; `emptyDir` 1Gi su `/prometheus`, retention 24h, no TLS. Il limite emptyDir non equivale a retention per dimensione. Una sostituzione del pod perde le serie storiche; restart del solo container mantiene il volume. L'hash della ConfigMap cambia al cambio config e causa rollout.

Configurazione finale:

```yaml
global:
  scrape_interval: 15s
  scrape_timeout: 5s
  evaluation_interval: 15s
scrape_configs:
  - job_name: frontend-dev
    metrics_path: /metrics
    dns_sd_configs:
      - names:
          - frontend-metrics.dev.svc.cluster.local
        type: A
        port: 9090
        refresh_interval: 15s
  - job_name: frontend-prod
    metrics_path: /metrics
    dns_sd_configs:
      - names:
          - frontend-metrics.prod.svc.cluster.local
        type: A
        port: 9090
        refresh_interval: 15s
```

`promtool check config` ha restituito SUCCESS; deploy DEV monitoring con pod 1/1 Running, 0 restart, TSDB started e Server is ready. ConfigMap iniziale `prometheus-config-29c5t5t7gk`. Dopo aggiunta PROD, validazione visiva 3/3 target UP, separati per job, scrape 2–3 ms (tempo scraping, non latenza business).

![Target DEV e PROD](evidence/targets-final.png)

## PromQL e RED Method

Query effettivamente utilizzate o proposte per la demo (indicate sotto). Per `rate` servono almeno due campioni; in assenza di traffico la divisione per zero può dare NaN. Le serie dei CounterVec possono non esistere prima del primo evento per label.

```promql
# Disponibilità, atteso DEV 1 e PROD 2
sum by (job) (up)
# Conteggio cumulativo per codice, validato
frontend_http_requests_total
# Throughput per ambiente, variante aggregata del test DEV
sum by (job) (rate(frontend_http_requests_total[5m]))
# Latenza media DEV in ms, validata
1000 * sum(rate(frontend_http_request_duration_seconds_sum{job="frontend-dev"}[5m]))
/ sum(rate(frontend_http_request_duration_seconds_count{job="frontend-dev"}[5m]))
# P95 DEV in ms, stimato
1000 * histogram_quantile(0.95, sum by (le) (rate(frontend_http_request_duration_seconds_bucket{job="frontend-dev"}[5m])))
# Error rate 5xx DEV, query proposta; 0 se nessuna serie 5xx ma traffico presente
100 * (sum(rate(frontend_http_requests_total{job="frontend-dev",status=~"5.."}[5m])) or vector(0))
/ sum(rate(frontend_http_requests_total{job="frontend-dev"}[5m]))
# Conteggi per replica, validato
sum by (job, instance) (frontend_http_requests_total)
```

Evidenze: 3.361 HTTP 200, 730 HTTP 302 e 1 HTTP 500 = 4.092 richieste (0,024% 5xx cumulativo); grafico rate circa 0,92 req/s all'ultimo punto, latenza media circa 28,5 ms; secondo grafico P95 circa 95 ms (query non visibile nello screenshot, interpretazione coerente con la sequenza). Non sono benchmark. Dopo promozione: DEV 5.742, PROD .35 2, PROD .34 3. Il loadgenerator è presente solo in DEV. L'utente ha successivamente confermato incremento del conteggio PROD dopo navigazione. Non dimostra distribuzione uniforme del carico.

![Counter e codici HTTP](evidence/counter.png)

![Rate DEV](evidence/rate.png)

![Latenza media DEV](evidence/latency.png)

![P95 — grafico](evidence/p95.png)

![Contatori distinti per replica](evidence/instances.png)

## Conclusioni e limiti

RED = Rate, Errors, Duration. Le metriche indicano un sintomo quantitativo; i log hanno permesso di diagnosticare l'HTTP 500 (runbook, caso C). Non abbiamo implementato alert rules, Alertmanager, Grafana, tracing distribuito, centralizzazione log o SLO misurati. Il monitoring è volutamente minimale, non HA e non persistente. Estensione possibile: PVC, alerting su `up` e tassi 5xx, registrazione di latenza per route template a cardinalità limitata, NetworkPolicy, TLS, scraping di tutti i backend.
