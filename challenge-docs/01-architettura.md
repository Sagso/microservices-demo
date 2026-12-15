# 01 — Architettura logica e tecnica

## Contesto e obiettivi

Online Boutique simula un negozio online, con catalogo, carrello, checkout, conversione di valuta, raccomandazioni e pubblicità. Il frontend Go espone un sito HTTP server-rendered, non una nuova API REST progettata per questa challenge. I servizi interni espongono RPC definite in protobuf; il pagamento e le altre integrazioni esterne sono simulate. Non è stato aggiunto un broker o un worker asincrono: il loadgenerator Locust è un workload di test indipendente, non un worker di business.

## Componenti effettivamente utilizzati

| Workload | Linguaggio | Responsabilità | Porta Service → container |
|---|---|---|---|
| frontend | Go | Web, sessione, orchestrazione richieste HTTP | 80 → 8080; metriche 9090 |
| productcatalogservice | Go | Catalogo e ricerca | 3550 |
| cartservice | C#/.NET | Carrello, accesso Redis | 7070 |
| redis-cart | Redis | Stato dei carrelli | 6379 |
| checkoutservice | Go | Orchestrazione ordine | 5050 |
| currencyservice | Node.js | Conversione valuta | 7000 |
| paymentservice | Node.js | Pagamento simulato | 50051 |
| shippingservice | Go | Preventivo/spedizione simulata | 50051 |
| emailservice | Python | Conferma ordine simulata | 5000 → 8080 |
| recommendationservice | Python | Raccomandazioni | 8080 |
| adservice | Java | Annunci | 9555 |
| loadgenerator | Python/Locust | Traffico sintetico, solo DEV | Nessun Service |

`frontend-external` era un secondo Service upstream (LoadBalancer), con EXTERNAL-IP Pending su kind. Il 15 dicembre è stato rimosso da DEV e PROD tramite il componente `non-public-frontend` e pruning Argo CD; Traefik continua a raggiungere il Service `frontend`. Lo shopping assistant è opzionale e non distribuito; il riferimento `SHOPPING_ASSISTANT_SERVICE_ADDR` rimane nella configurazione upstream. Non è stato attivato il componente Google Cloud Operations/Istio.

## Diagramma dei flussi applicativi

```mermaid
flowchart LR
  U[Browser / curl] -->|HTTP 8080 port-forward| T[Traefik :80]
  T -->|Host DEV o PROD| F[frontend :8080]
  L[Locust solo DEV] -->|HTTP| F
  F -->|gRPC| P[productcatalogservice]
  F -->|gRPC| C[cartservice]
  F -->|gRPC| K[checkoutservice]
  F -->|gRPC| V[currencyservice]
  F -->|gRPC| R[recommendationservice]
  F -->|gRPC| S[shippingservice]
  F -->|gRPC| A[adservice]
  R -->|gRPC| P
  K -->|gRPC| P
  K -->|gRPC| C
  K -->|gRPC| V
  K -->|gRPC| S
  K -->|gRPC| PAY[paymentservice]
  K -->|gRPC| E[emailservice]
  C -->|RESP TCP 6379 con AUTH| DB[(Redis)]
```

[Versione statica del diagramma](diagrams/01-architettura-1.svg)

Il diagramma rappresenta un singolo ambiente; DEV e PROD replicano i componenti, non condividono Redis. Traefik usa gli Ingress e i backend Service/endpoint. Non si presume che inoltri obbligatoriamente attraverso il ClusterIP: l'implementazione può selezionare gli endpoint direttamente.

## Contratti e configurazione dei collegamenti

| Caller | Variabile / target | Protocollo |
|---|---|---|
| frontend | PRODUCT_CATALOG_SERVICE_ADDR=productcatalogservice:3550 | gRPC |
| frontend | CURRENCY_SERVICE_ADDR=currencyservice:7000 | gRPC |
| frontend | CART_SERVICE_ADDR=cartservice:7070 | gRPC |
| frontend | RECOMMENDATION_SERVICE_ADDR=recommendationservice:8080 | gRPC |
| frontend | SHIPPING_SERVICE_ADDR=shippingservice:50051 | gRPC |
| frontend | CHECKOUT_SERVICE_ADDR=checkoutservice:5050 | gRPC |
| frontend | AD_SERVICE_ADDR=adservice:9555 | gRPC |
| frontend | SHOPPING_ASSISTANT_SERVICE_ADDR=shoppingassistantservice:80 | Opzionale, non deployato |
| checkoutservice | PRODUCT_CATALOG_SERVICE_ADDR, CART_SERVICE_ADDR, CURRENCY_SERVICE_ADDR, SHIPPING_SERVICE_ADDR | gRPC, stesse porte sopra |
| checkoutservice | PAYMENT_SERVICE_ADDR=paymentservice:50051 | gRPC |
| checkoutservice | EMAIL_SERVICE_ADDR=emailservice:5000 | gRPC |
| recommendationservice | PRODUCT_CATALOG_SERVICE_ADDR=productcatalogservice:3550 | gRPC |
| cartservice | REDIS_ADDR=redis-cart:6379,password=$(REDIS_PASSWORD) | RESP/TCP |
| loadgenerator | FRONTEND_ADDR=frontend:80 (init e main) | HTTP |

RPC individuate in `protos/*.proto`: CartService (AddItem, GetCart, EmptyCart), RecommendationService (ListRecommendations), ProductCatalogService (ListProducts, GetProduct, SearchProducts), ShippingService (GetQuote, ShipOrder), CurrencyService (GetSupportedCurrencies, Convert), PaymentService (Charge), EmailService (SendOrderConfirmation), CheckoutService (PlaceOrder), AdService (GetAds). Totale 9 servizi, 15 metodi. Nel codice checkout `mustMapEnv` acquisisce `EMAIL_SERVICE_ADDR`, `mustConnGRPC` prepara la connessione, `pb.NewEmailServiceClient(...).SendOrderConfirmation` invoca l'RPC; nel servizio Python è implementata `SendOrderConfirmation` in `email_server.py`.

## Networking verificato

Durante il deploy iniziale nel namespace `prova`, i Service ClusterIP sono stati confrontati con label dei pod ed EndpointSlice. Esempio: emailservice espone 5000, indirizza 8080 del pod. Il DNS restituisce il ClusterIP, non il numero di porta. Service selector ed EndpointSlice determinano i backend; EndpointSlice è metadato di discovery e non un componente attraversato dai pacchetti. Il resolver del pod mostrava `search prova.svc.cluster.local svc.cluster.local cluster.local`, nameserver `10.96.0.10`, `ndots:5`. Il FQDN con punto finale risolveva senza suffissi aggiuntivi. TCP su emailservice 5000, frontend 80 e Redis 6379 riuscito; HTTP frontend 200 e Redis +PONG (prima di AUTH). I test TCP attestano raggiungibilità, non correttezza semantica dell'RPC. I checkout funzionanti hanno fornito verifica end-to-end delle chiamate applicative.

## Distribuzione finale

```mermaid
flowchart TB
  B[Browser localhost:8080] --> TR[Traefik namespace traefik]
  TR -->|dev.boutique.localhost| D
  TR -->|prod.boutique.localhost| P
  subgraph DEV[Namespace dev]
    D[Frontend 1 replica] --> DS[Servizi interni]
    DS --> DR[(Redis emptyDir)]
    DL[Loadgenerator] --> D
    DM[Headless frontend-metrics]
  end
  subgraph PROD[Namespace prod]
    P[Frontend 2 repliche] --> PS[Servizi interni]
    PS --> PR[(Redis emptyDir)]
    PM[Headless frontend-metrics]
  end
  subgraph MON[Namespace monitoring]
    M[Prometheus :9090] --> TS[(TSDB emptyDir)]
  end
  M -. DNS discovery .-> DM
  M -. DNS discovery .-> PM
  M -->|GET /metrics sui pod| D
  M -->|GET /metrics su ciascun pod| P
  S[challenge/l2] --> G[GitHub Actions CI]
  G --> H[GHCR digest]
  G -->|commit validato e promozione manuale| REL[gitops/release]
  H -. digest selezionato negli overlay .-> REL
  REL --> AR[Argo CD / AppProject boutique]
  AR --> D
  AR --> P
  AR --> M
```

[Versione statica del diagramma](diagrams/01-architettura-2.svg)

| Caratteristica | DEV | PROD |
|---|---|---|
| Namespace | dev | prod |
| Deployment applicativi | 12 | 11 |
| Pod applicativi attesi | 12 | 12 |
| Frontend | 1 | 2 |
| Loadgenerator | Presente | Escluso |
| FRONTEND_MESSAGE | Development Environment | Production Environment |
| Redis Secret | Specifico ambiente | Specifico ambiente |
| Ingress | dev.boutique.localhost | prod.boutique.localhost |
| Prometheus job | frontend-dev | frontend-prod |

Le 12 risorse Deployment DEV comprendono 10 microservizi (frontend incluso), Redis e loadgenerator. In PROD 11 Deployment perché manca loadgenerator, ma due frontend. La base include le risorse SA upstream più Redis; il componente without-loadgenerator rimuove il Deployment ma può lasciare il relativo SA. La separazione è logica: condivisione del nodo, rete non isolata, nessuna HA reale.

## Scelte e trade-off

Kustomize anziché duplicare manifest o introdurre Helm per l'app: riuso della base upstream e differenze leggibili. Helm è usato per Traefik. kind evita dipendenze cloud. Redis `emptyDir` rende il lab ripetibile, ma la perdita del pod comporta perdita dei carrelli. Frontend e servizi sono configurati tramite env e riferimenti Service DNS; ConfigMap per parametri non sensibili e Secret separati per Redis. gRPC interno non cifrato. Il percorso di monitoraggio usa un listener separato da quello applicativo, ma non costituisce isolamento di sicurezza in assenza di NetworkPolicy.

## Controllo GitOps e ownership

Tre Application (`boutique-dev`, `boutique-prod`, `boutique-monitoring`) puntano allo stesso branch di rilascio, a tre path distinti. Argo CD genera manifest Kustomize, li confronta con lo stato effettivo e riconcilia; Kubernetes esegue i rollout. Il chart Traefik, il bootstrap Argo CD e i Secret Redis rimangono gestiti separatamente. Le Application sono versionate ma non autoapplicate da se stesse. I Namespace sono protetti da `Prune=false,Delete=false`. Il controller standard Argo CD ha RBAC ampio, limitato a livello logico dal progetto; non equivale a isolamento multi-tenant forte. Nessun gate di promozione PROD indipendente. Per evidenze e limiti vedere [GitOps](09-gitops.md).
