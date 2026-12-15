# 09 — GitOps e Continuous Delivery con Argo CD

**15 dicembre 2026 — implementazione e test nel laboratorio kind.** Il ciclo è Continuous Delivery con promozione manuale del commit validato, non Continuous Deployment integralmente automatico. Il job CI non accede al cluster; Argo CD recupera il Desired State da Git. Le Application sono bootstrap manuale versionato, non gestite da un app-of-apps.

## Architettura e responsabilità

```mermaid
flowchart TD
  DEV[challenge/l2: sorgenti e manifest] --> CI[GitHub Actions: test e rendering]
  CI -->|frontend modificato| IMG[Build e push GHCR]
  IMG -. digest selezionato negli overlay .-> DEV
  CI -->|commit validato e promozione manuale| REL[gitops/release]
  REL --> RS[Argo CD repo-server: Kustomize]
  RS --> AC[Application controller: compare e sync]
  AC --> KD[Kubernetes DEV]
  AC --> KP[Kubernetes PROD]
  AC --> KM[Monitoring]
  S[Secret provisionati separatamente] --> KD
  S --> KP
```

[Versione statica del diagramma](diagrams/09-gitops-6.svg)

Il progetto `boutique` autorizza il repository del fork, il cluster locale e le destinazioni `dev`, `prod`, `monitoring`; fra le risorse cluster-scoped autorizza il tipo Namespace. Questa allowlist non limita da sola i nomi di ogni Namespace o tutte le risorse namespaced; in produzione usare policy admission, progetti separati, RBAC utenti e controller limitato. Tutte le Application puntano a `gitops/release`, perciò la promozione di una modifica nella base comune può impattare entrambi gli ambienti. La CI è un controllo procedurale, non una branch protection dimostrata. Per rollout enterprise prevedere revisioni indipendenti e gate PROD.

| Application | Path Kustomize | Destinazione |
|---|---|---|
| boutique-dev | kustomize/overlays/dev | dev |
| boutique-prod | kustomize/overlays/prod | prod |
| boutique-monitoring | kustomize/monitoring | monitoring |

## 1. Migrazione dei Secret e prerequisiti

Prima del lavoro: tutti i 35 pod elencati Ready (24 workload, 8 kube-system, 1 local-path, 1 monitoring, 1 Traefik); nodo kind 1,613 GiB / 7,676 GiB RAM (21,01%); requests CPU 3990m (49%), RAM 2962Mi (37%), limits CPU 5850m (73%), RAM 5552Mi (70%). Il repo era pulito su `challenge/l2`. Questi dati indicano margine, non una garanzia di capacità sotto carico.

I Secret Kustomize con hash esistevano già: DEV `redis-credentials-bhk97f7529`, PROD `redis-credentials-9d69b24h8t`. I file `.env` ignorati da Git impedivano il rendering sul repo-server. Verificata l'uguaglianza del dato Base64 presente nel cluster e di quello calcolato con `kubectl create secret --dry-run=client -o jsonpath` senza stampare il valore; creati i Secret stabili `redis-credentials` in entrambi i namespace. Rimossi `secretGenerator` dai due overlay. Il base già riferiva il nome logico. Dry-run server e apply DEV, poi PROD: soltanto cartservice e redis-cart hanno cambiato Pod Template; entrambi Ready, zero restart nei nuovi pod. Test Redis senza password NOAUTH, autenticato PONG; carrello funzionante. Nessuna esposizione dei valori su Git. I vecchi Secret con hash sono stati conservati per rollback storico: non scompaiono con apply, né sono automaticamente tracciati da Argo CD.

Workflow aggiornato rimuovendo generazione e rimozione delle password temporanee. Git check-ignore e git ls-files hanno confermato rispettivamente esclusione e assenza di tracking. Rendering DEV/PROD e workflow riusciti senza file Secret su runner; build skipped. Commit subject `refactor: decouple Redis secrets from Kustomize for GitOps` (SHA non riportato). Rotazione futura: nome stabile significa che un update del Secret non causa un rollout automatico. Gestire credenziali con lifecycle coordinato. Redis usa emptyDir, la sostituzione del pod può perdere carrelli.

## 2. Bootstrap e accesso

File `kustomize/argocd/namespace.yaml`, `kustomize/argocd/kustomization.yaml` con namespace argocd e risorsa remota `https://raw.githubusercontent.com/argoproj/argo-cd/v3.6.6/manifests/install.yaml`. `kubectl kustomize` ha prodotto 61 risorse: 3 ClusterRole, 3 ClusterRoleBinding, 7 ConfigMap, 3 CRD, 6 Deployment, 1 Namespace, 7 NetworkPolicy, 6 Role, 6 RoleBinding, 2 Secret, 9 Service, 7 ServiceAccount, 1 StatefulSet. Immagini osservate: `quay.io/argoproj/argocd:v3.6.6`, `ghcr.io/dexidp/dex:v2.46.0`, `public.ecr.aws/docker/library/redis:8.10.1-alpine`. Le NetworkPolicy hanno effetto solo se supportate dal CNI. Installazione non-HA con `kubectl apply --server-side -k kustomize/argocd`, senza force-conflicts. Server-side apply evita il limite delle annotazioni client-side delle CRD. 7/7 pod Ready; Dex un restart all'avvio, gli altri zero; tre CRD registrate; la creazione delle Application conferma che l’API è disponibile. RAM 2,312 GiB (30,13%).

| Componente | Responsabilità |
|---|---|
| application-controller | confronto e riconciliazione delle risorse target |
| repo-server | Git, generazione dei manifest |
| server | API e UI |
| redis | cache interna, separata da Redis applicativo |
| dex-server | integrazione identity provider |
| applicationset-controller | generazione di Application (non usato per il lab) |
| notifications-controller | notifiche (non configurate) |

UI tramite port-forward `8083:443` del Service argocd-server, TLS locale autofirmato; password iniziale letta esclusivamente in locale dal Secret, mai salvata. AppProject `argocd/project.yaml` creato con dry-run. CI estesa al rendering del bootstrap. Commit `d75465ad`, CI verde; branch `gitops/release` creato a quel commit e pubblicato.

![UI Argo CD dopo il bootstrap, prima di creare Application](evidence/argocd-bootstrap.png)

![Step di rendering del bootstrap aggiunto alla CI](evidence/ci-argocd.png)

## 3. Adozione DEV e stato di salute

Creata Application con `automated.enabled: false`, repo fork, targetRevision `gitops/release`, path `kustomize/overlays/dev`, destination locale, project `boutique`. Prima del sync: OutOfSync, Progressing. Il DIFF mostrava soltanto aggiunta tracking ID; l'annotazione era assente sul Deployment. Sync manuale senza prune/force/replace: Synced; 12/12 pod Ready, nessun pod ricreato. Tracking osservato `boutique-dev:apps/Deployment:dev/frontend`.

![Application DEV prima dell'adozione](evidence/argocd-adoption.png)

![DIFF della ConfigMap: solo tracking ID](evidence/argocd-diff.png)

### Diagnosi Progressing

La UI identificava Service `frontend-external` (LoadBalancer con EXTERNAL-IP pending) e Ingress `frontend-ingress` (ADDRESS vuoto). Non c'era provider LoadBalancer nel laboratorio, l'accesso era Traefik ClusterIP con port-forward. La configurazione Traefik riportava `--providers.kubernetesingress.ingressendpoint.publishedservice=traefik/traefik`; Service ClusterIP `10.96.40.212`, ExternalIP assente; Ingress `.status` era `{"loadBalancer":{}}`. Log senza errori evidenti di routing, con warning di sicurezza e nuova release disponibile. Dall'analisi del sorgente **v3.8.0** di Traefik, `updateIngressStatus` per ClusterIP itera `service.Spec.ExternalIPs` e non usa il ClusterIP come fallback. Gli health check Argo CD di Ingress/LoadBalancer cercano un IP/hostname nello status. La mancanza di status non prova indisponibilità; verificare HTTP, pod e log. Non è stato introdotto un health override o un indirizzo fittizio. In produzione, esporre Traefik con un meccanismo supportato e status coerente; valutare i warning e aggiornamenti in ambiente separato.

### Pruning del LoadBalancer superfluo

Componente upstream `kustomize/components/non-public-frontend/kustomization.yaml` usa patch `$patch: delete` sul Service `frontend-external`. Aggiunto all'overlay DEV, render confermato senza Service, commit `df21f888`, CI verde, promozione. Argo CD vedeva OutOfSync; `requiresPruning==true` riportava solo `Service dev frontend-external`. Sync manuale con Prune, conferma esplicita nella UI: Service NotFound, Application Synced/Progressing, HTTP 200 tramite Traefik. Il port-forward 8088 era occupato: utilizzata porta locale 8080, nessuna modifica al Service.

![Rilevamento della revisione df21f888, ancora non applicata](evidence/argocd-new-revision.png)

![Conferma pruning: una sola risorsa, frontend-external DEV](evidence/argocd-prune.png)

## 4. Auto Sync, Self Healing e rollback

Configurazione finale delle tre Application (stessa policy; path e destinazioni diverse):

```yaml
spec:
  # source, destination e project omessi qui; vedere manifest nel repo
  syncPolicy:
    automated:
      enabled: true
      prune: true
      selfHeal: true
      allowEmpty: false
```

`enabled` attiva la sincronizzazione automatica, `prune` rimuove risorse tracciate non dichiarate, `selfHeal` corregge drift live, `allowEmpty: false` evita il pruning automatico di un'app senza target. Quest'ultimo non protegge da ogni cancellazione. Durante la modifica DEV è stato intercettato dal dry-run `unknown field "spec.destination.automated"`: errore di indentazione, corretto mettendo syncPolicy allo stesso livello di destination. Dry-run e apply riusciti, policy letta dal cluster.

### Self Healing (test eseguito)

`kubectl scale deployment/frontend --replicas=2 -n dev` ha introdotto drift rispetto a 1 replica in Git. Watch Deployment: `1/1` → `1/2` (seconda replica creata) → `1/1`, UP-TO-DATE torna 1. La seconda replica non è diventata Ready prima della riconciliazione. Application Synced; `.status.operationState.operation.initiatedBy` = `{"automated":true}`. Nessun comando di scale inverso.

### Auto Sync (test eseguito)

Modificato `FRONTEND_MESSAGE=Development Environment - GitOps` nell'overlay DEV. Commit `30969235`, CI riuscita, promozione. Prima: ConfigMap `frontend-config-kf2dk67g95`, HTTP mostra messaggio originale. Tentativo `printenv` nel container distroless fallito (eseguibile assente); corretta verifica con ConfigMap e HTTP, senza aggiungere utility all'immagine. Dopo la promozione, senza sync/refresh/apply manuale, nuovo pod `frontend-747b7c94f4-sxbc7` Ready a 12s dall'avvio; vecchio pod `frontend-5c8dc945b-mvn8k` terminato dopo readiness del nuovo. Lo stato Error osservato durante terminazione del vecchio pod non è stato investigato ulteriormente; rollout status riuscito. Nuova ConfigMap `frontend-config-k4m2bkt795`, precedente pruned. Commit sincronizzato corretto, initiatedBy automated, messaggio `- GitOps` visibile. Nessuna garanzia di downtime zero ricavabile da questi campioni.

### Rollback GitOps (test eseguito)

`git revert --no-edit 30969235`, commit `0c786cbb`, CI verde, promozione. Prima richiesta HTTP mostrava ancora `- GitOps`: non è stata forzata alcuna azione. Entrambi i branch risultavano al nuovo SHA, Argo CD Synced / operation Succeeded. Dopo la riconciliazione e il rollout l'applicazione mostrava solo `Development Environment`, confermato dall'operatore. La differenza iniziale è compatibile con il tempo di rilevamento/rolling update; non è stata misurata la durata esatta. Il test dimostra rollback della configurazione, non rollback di stato Redis o immagine. Il rollback immagine con `rollout undo` era stato verificato prima di Argo CD (runbook B).

## 5. PROD, Monitoring e protezione Namespace

Dopo il test DEV, Application PROD creata con auto sync disabilitato. DIFF solo tracking, sync senza prune: 12/12 pod Ready, due frontend invariati; tracking `boutique-prod:/Service:prod/frontend-external`. Aggiunte annotazioni `argocd.argoproj.io/sync-options: Prune=false,Delete=false` ai Namespace dev, prod e monitoring. Aggiunto componente non-public-frontend PROD oltre a without-loadgenerator. Commit `51a8b306`, validazione e promozione. DEV applica automaticamente l'annotazione; PROD OutOfSync, solo frontend-external candidato al pruning; sync manuale con prune, NotFound, HTTP 200, annotazioni namespace verificate. Abilitata policy automatica PROD.

Monitoring creato con auto sync disabilitato: OutOfSync/Healthy, sync manuale, Synced/Healthy; Prometheus stesso pod 1/1, zero restart. Namespace protetto, abilitata policy automatica. Verificate le tre syncPolicy identiche. Le annotazioni proteggono il Namespace dalle operazioni Argo CD specificate, non da delete diretti, policy esterne o ogni forma di rimozione di risorse interne. Con Secret preprovisionati evitare eliminazione a cascata del Namespace.

Tre file Application e path trigger `argocd/**` nella CI, commit `b82ca129`, pubblicato e promosso. Il trigger non costituisce una validazione completa dello schema Application: i manifest sono stati validati via server dry-run. Le Application non sono self-managed: modifiche future alla loro spec richiedono bootstrap/apply esplicito, non basta il push del file.

## 6. Stato finale e smoke test

| Controllo | Evidenza |
|---|---|
| Branch remoto sviluppo e release | b82ca12944aa6f65dc609fcb25e06713b3a2979a |
| DEV / PROD | Synced, Progressing (Ingress Status noto) |
| Monitoring | Synced, Healthy |
| Pod | 42/42 Running e Ready: 12 DEV, 12 PROD, 7 Argo CD, 8 kube-system, 1 local-path, 1 monitoring, 1 Traefik |
| Frontend | DEV `Development Environment`, PROD `Production Environment` |
| Redis | NOAUTH senza password e PONG con password, entrambi gli ambienti |
| Consumo nodo | 2,659 GiB / 7,676 GiB (34,64% RAM), CPU 34,79%; istantanea |
| Target, checkout, revisione finale, repo pulito | conferma generale conclusiva del candidato; non disponibili output separati di tutte queste ultime verifiche |

Nell'ultimo output analitico Argo CD mostrava PROD a `b82ca129`, DEV e Monitoring ancora a `51a8b306`; il commit non cambiava manifest target e quindi non richiedeva rollout. La successiva conferma generale è coerente con riconciliazione completata, ma non costituisce una cattura del nuovo SHA per ogni Application. Non dichiarare una nuova installazione clean clone né test di auto sync distruttivi ripetuti in PROD/Monitoring. Le funzionalità automatiche sono state testate specificamente in DEV; PROD e Monitoring configurati e verificati operativi.

## Riferimenti tecnici

Consultati per l'analisi del 15 dicembre 2026:

- [Argo CD — Automated Sync](https://argo-cd.readthedocs.io/en/stable/user-guide/auto_sync/)
- [Argo CD — Sync Options](https://argo-cd.readthedocs.io/en/stable/user-guide/sync-options/)
- [Argo CD — Resource Health](https://argo-cd.readthedocs.io/en/stable/operator-manual/health/)
- [Argo CD — Secret Management](https://argo-cd.readthedocs.io/en/stable/operator-manual/secret-management/)
- [Traefik v3.8.0 — sorgente ingress provider](https://github.com/traefik/traefik/blob/v3.8.0/pkg/provider/kubernetes/ingress/kubernetes.go)
