# 05 — Assessment Krateo e proposta di integrazione

**Stato: proposta progettuale, non PoC eseguita.** Assessment redatto il 15 dicembre 2026 con supporto AI e documentazione ufficiale; da discutere nel colloquio. L'installazione di Krateo non è necessaria per eseguire il workload attuale.

## Problema di Platform Engineering

La challenge ha prodotto un percorso ripetibile, ma oggi il team consumer deve conoscere Docker, Kustomize, namespace, secret, ingress, pipeline e Prometheus. La creazione di un nuovo ambiente richiede modifiche manuali agli overlay, configurazioni DNS e approvazioni. Un Internal Developer Platform può offrire un'interfaccia self-service con parametri controllati e guardrail, riducendo il carico operativo e uniformando i rilasci. Il golden path non elimina Kubernetes: ne astrae i dettagli ripetitivi, mantenendo proprietà, audit e possibilità di troubleshooting.

## Come opera Krateo

Krateo PlatformOps comprende un layer di composizione operativa (KCO) e un portale composable (KCP). Nella documentazione ufficiale 3.0.0, Core Provider osserva una CompositionDefinition che riferisce un Helm chart con `values.schema.json`, genera una CRD versionata e avvia un Composition Dynamic Controller (CDC). Una Composition è una istanza della CRD; il CDC gestisce il ciclo di vita della release Helm. Chart Inspector analizza le risorse del chart e supporta la definizione dei permessi necessari. Il portale può presentare form, schede di stato e azioni basate su widget configurati come risorse Kubernetes. Non è automaticamente equivalente a un CI runner o a un sistema GitOps: tali integrazioni vanno progettate e autorizzate.

Fonti ufficiali consultate il 15/12/2026:

- Architettura e chart requirements: https://docs.krateo.io/key-concepts/kco/architecture/
- Core Provider: https://docs.krateo.io/key-concepts/kco/core-provider/overview/
- Workflow CDC e Chart Inspector: https://docs.krateo.io/key-concepts/kco/cdc/workflow/
- CompositionDefinition: https://docs.krateo.io/how-to-guides/kco-operations/deploy-composition-definition/
- Composition: https://docs.krateo.io/how-to-guides/kco-operations/create-composition/
- Portale e widget: https://docs.krateo.io/key-concepts/kcp/frontend/overview/
- Quickstart: https://docs.krateo.io/quickstart/

## Strategia proposta

Preservare Kustomize, pipeline verificata e Argo CD già operativo. In una prima PoC, costruire un chart Helm dedicato al golden path (o adattare quello upstream dopo aver verificato equivalenza con la base modificata), includere `values.schema.json`, versionare e pubblicare il chart. Non assumere che Krateo consumi direttamente un overlay Kustomize come CompositionDefinition. Due percorsi alternativi:

1. **Helm lifecycle diretto via CDC:** il chart converte i template applicativi, con ownership esclusiva del CDC sulle risorse. CI costruisce immagini e chart, il consumer crea una Composition, CDC esegue il rilascio. Non applicare manualmente Kustomize sulle stesse risorse.
2. **GitOps indiretto (preferibile se si conserva Kustomize):** il chart di composizione gestisce risorse di scaffolding e/o una Application Argo CD che punta al repository e all'overlay approvato. Il controller GitOps è l'unico owner del workload; Krateo espone richiesta, stato e workflow di promozione. Argo CD è già installato e validato per tre Application; manca soltanto l’integrazione con Krateo, che qui resta concettuale. La creazione di repository, PR e pipeline richiede provider/API e credenziali dedicate, non è automatica. Il workflow attuale è attivato da push su `challenge/l2`, non da PR: per il golden path occorre introdurre un controllo PR oppure validare il commit integrato prima della promozione.

Per minimizzare la duplicazione, si propone di valutare per primo il percorso 2, poi il percorso 1 se il team intende standardizzare Helm come packaging. Il diagramma mostra il percorso 2.

```mermaid
flowchart TD
  U[Team consumer] --> F[Portale Krateo: form golden path]
  F --> C[Composition: parametri validati]
  B[Platform team: chart + schema versionati] --> CD[CompositionDefinition]
  CD --> CP[Core Provider: CRD + CDC]
  CP --> W[CDC]
  C --> W
  W --> I[Chart Inspector e RBAC]
  W --> G[Scaffolding / PR / risorsa GitOps]
  G --> R[Git: overlay e digest proposti]
  R --> CI[GitHub Actions: test e build]
  CI --> IMG[GHCR: digest immutabile]
  IMG -. digest in PR .-> R
  CI -->|approvazione e promozione| REL[gitops/release]
  REL --> A[Argo CD: owner workload]
  A --> K[Namespace, servizi, ingress, secret references]
  K --> M[Prometheus: metriche per ambiente]
  M -. status/link .-> F
```

[Versione statica del diagramma](diagrams/05-krateo-5.svg)

Il flusso di PR e integrazione GitOps è concettuale. Il golden path deve consentire approvazione umana per PROD, rollback tramite Git revert e status osservabile. Non esporre al consumer permessi cluster-admin.

## Parametri e guardrail

| Parametro | Esempio | Vincolo / gestione |
|---|---|---|
| serviceName | online-boutique | DNS label, naming policy |
| environment | dev | enum dev/prod; PROD con approvazione |
| namespace | boutique-team-a-dev | naming e ownership, niente namespace arbitrari |
| owner | team-commerce | gruppo IAM verificato |
| tier | internal-demo | enum e policy risorse/SLO |
| repository | github.com/Sagso/microservices-demo | allowlist organizzazioni e branch |
| revision/path | gitops/release, kustomize/overlays/dev | branch protetto / commit approvato |
| imageDigest | sha256:f2e95172… | digest immutabile, registry allowlist |
| frontendReplicas | 1 | limiti per tier; PROD ≥2 nel lab |
| resources | CPU e RAM | min/max, ResourceQuota e LimitRange |
| ingressHost | boutique-team-a-dev.example.internal | unicità, allowlist dominio, TLS in produzione |
| redisSecretRef | redis-credentials | riferimento, non valore; external secret manager |
| monitoring | true | discovery e label obbligatorie |
| loadgenerator | true | consentito solo DEV |

Esempio YAML concettuale (non corrisponde a una CRD esistente; non eseguire `kubectl apply`):

```yaml
# Blueprint logico: schema da implementare nel chart e nella Composition generata
serviceName: online-boutique
environment: dev
namespace: boutique-team-a-dev
owner: team-commerce
tier: internal-demo
repository:
  url: https://github.com/Sagso/microservices-demo
  revision: gitops/release
  path: kustomize/overlays/boutique-team-a-dev
  # Esempio futuro: percorso da creare e approvare.
image:
  repository: ghcr.io/sagso/microservices-demo/frontend
  digest: sha256:f2e95172da451257988855436b03e7d8b1a389f7207941bd08497f7732fa77a0
frontend:
  replicas: 1
  resources:
    requests: {cpu: 100m, memory: 128Mi}
    limits: {cpu: 500m, memory: 256Mi}
ingress:
  host: boutique-team-a-dev.example.internal
  tls: true
redis:
  existingSecret: redis-credentials
monitoring:
  enabled: true
loadgenerator:
  enabled: true
```

I valori risorse/host/TLS sono esempi progettuali, non valori rilevati nei manifest attuali. Per riusare gli overlay occorre parametrizzare namespace, host, config e discovery Prometheus: oggi sono fissi a dev/prod. L'owner potrebbe creare namespace e PR tramite provider con scope minimo; l'istanza applicativa non deve poter leggere Secret di altri team.

## Estensioni e responsabilità

- Kubernetes: namespace, deployment, service, ingress, policy, quota, RBAC; status Ready ed eventi nel portale.
- Pipeline: link a GitHub Actions e artefatti, trigger/PR con autorizzazione, separazione build e release, digest e audit.
- Database/servizi esterni: Redis gestito con secret reference e TLS; eventuali risorse cloud via provider dedicato, evitando credenziali cloud nel CR. Separare lifecycle dei dati da quello del frontend; deletion richiede retention e approvazione.
- Monitoring: standardizzare endpoint, label owner/environment e job discovery; visualizzare status/metriche e link a Prometheus. Oggi la config ha due job DNS espliciti, da generalizzare per ambienti arbitrari con discovery controllata.

## Benefici, prerequisiti e rischi

Benefici: riduzione errori manuali, onboarding più rapido, schema validato, catalogo di servizi e ownership, versioning, standardizzazione sicurezza e osservabilità. Prerequisiti: cluster dedicato con capacità, compatibilità/versione Krateo, chart e schema testati, autenticazione portale e RBAC, gestione segreti, registry accessibile, accesso controllato ad Argo CD, politiche namespace/ingress e audit. Rischi: costo operativo di nuovi controller, duplicazione Helm/Kustomize, privilege escalation via blueprint troppo permissivi, drift se owner multipli, cancellazione involontaria di dati, dipendenze esterne e aggiornamenti versione. Mitigare con chart review, schema restrittivo, least privilege, isolamento, policy admission e test upgrade/delete.

## Roadmap e criteri PoC

1. Installare Krateo in cluster separato, fissare versioni e verificare stato; non alterare il lab consegnato.
2. Preparare chart minimale che genera un namespace applicativo di test o una risorsa GitOps; `values.schema.json` con enum e vincoli.
3. Registrare CompositionDefinition e verificare Ready, CRD generata e CDC. Creare Composition DEV con utente non admin.
4. Verificare deployment, DNS, HTTP 200, metriche UP e assenza di accessi Secret cross-namespace; provare parametro invalido e verificare rifiuto.
5. Simulare upgrade/rollback e cancellazione controllata; misurare tempo onboarding, errori manuali, audit e ownership. PROD solo dopo policy/approvazioni.

**Decisione:** non adottare Krateo immediatamente nel laboratorio per preservare semplicità e riproducibilità. La proposta soddisfa il punto aperto come assessment/blueprint; non si dichiara alcun risultato sperimentale di Krateo. La discussione tecnica della proposta è prevista al colloquio.

## Disegno concreto per il laboratorio attuale

La prima integrazione non dovrebbe installare un secondo Online Boutique né duplicare i Deployment. Il platform team pubblica un chart `boutique-golden-path` versionato con schema e template che rappresentano **solo** le risorse di onboarding (richiesta, configurazione e, in un namespace amministrativo controllato, una nuova Application). La Composition non deve riconciliare direttamente i Deployment già governati da Argo CD. Per evitare collisioni, il consumer non può richiedere i namespace `dev`, `prod`, `monitoring`, `argocd` o `traefik` esistenti: si crea un overlay per un ambiente nuovo, si aggiunge una destinazione autorizzata attraverso revisione del platform team e si usa un nome Application univoco. Oggi gli overlay sono hard-coded: cambiare soltanto `destination.namespace` non basta. Occorre generare un overlay con Namespace, host, repliche, Secret reference e discovery compatibili, verificare rendering e CI, poi promuovere il commit.

### Flusso di provisioning e governance proposto

| Fase | Responsabile | Artefatto / controllo |
|---|---|---|
| Richiesta | Consumer | Form Krateo: nome, owner, ambiente, tier, risorse, host; nessuna password |
| Validazione | Schema della Composition + policy | Tipi, range, enum; verifica univocità e autorizzazione owner lato servizio/policy, non solo JSON Schema |
| Scaffolding | Provider o servizio di automazione con credenziali dedicate | PR con nuovo overlay, discovery Prometheus e riferimenti a Secret esistenti; non push diretto su release |
| Build e approvazione | GitHub Actions + platform team | CI verde, digest approvato, gate PROD da introdurre separatamente |
| Provisioning | Platform team / secret manager | Namespace e Secret predisposti, `AppProject` autorizzato; nessun valore sensibile in Composition o Git |
| Deploy | Argo CD | Application punta al path approvato; unico controller del workload |
| Catalogo e operazioni | Krateo Portal | Link a Git, CI, Argo CD, Prometheus; stato GitOps e smoke test distinti |
| Decommissioning | Platform team | Revoca accessi, rimozione controllata Application, retention dati e conferma esplicita |

Il progetto `boutique` attuale consente solo i tre namespace già esistenti: una nuova destinazione richiede modifica revisionata. Il chart e il provider devono evitare di concedere al consumer la possibilità di creare Application verso cluster/namespace arbitrari. Proteggere Namespace e dati con policy di admission, non soltanto guardrail del form. La PoC deve verificare il comportamento di cancellazione della Composition e della relativa Application, inclusi finalizer, pruning e risorse persistenti. Il chart non deve introdurre un secondo proprietario per le Application già bootstrap manualmente. Il portale può mostrare i link agli strumenti; una dashboard integrata e le chiamate API sono sviluppi ulteriori, non caratteristiche dimostrate in questa challenge.

### Criteri di successo misurabili (proposti, non risultati)

- Una richiesta DEV valida produce un overlay revisionabile, CI verde, una Application distinta e pod Ready; nessun intervento manuale `kubectl apply` sui workload.
- Parametri fuori policy e destinazioni riservate sono rifiutati; nessun Secret in Git, log o output della UI.
- Dal catalogo si può risalire a owner, repository, digest e revisione; HTTP e metriche sono verificabili.
- Una nuova versione del golden path è testabile senza modificare le istanze attive; rollback tramite commit e policy di cancellazione verificati.

**Sintesi da colloquio:** Krateo standardizza il modo in cui un team richiede e consuma una piattaforma; Argo CD riconcilia il deployment dichiarato in Git; GitHub Actions testa e produce artefatti. La combinazione è sensata quando si devono replicare onboarding e governance per più team. Con due ambienti fissi e un singolo candidato il costo di ulteriori controller e provider supera il beneficio immediato. Si propone quindi una PoC separata, non una seconda piattaforma non validata.
