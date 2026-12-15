# 07 — Demo tecnica e matrice di conformità

## Apertura (proposta di esposizione)

«Ho scelto Online Boutique perché permette di analizzare un'applicazione cloud-native già esistente e concentrarmi sull'operatività. Ho creato una base Kustomize comune con due ambienti logici su kind, aggiunto ingress e configurazioni, protetto Redis, ridotto i permessi, automatizzato test e build del frontend e introdotto metriche applicative native. Ho validato rollout e rollback, e utilizzato Prometheus e log per diagnosticare un errore reale della simulazione. La promozione è manuale, il deploy è automatico tramite Argo CD, con pruning, self healing e rollback dichiarativo verificati; Krateo è una proposta per rendere il percorso self-service.»

## Sequenza demo (circa 20–25 minuti, modulabile)

| Step traccia | Dimostrazione | Evidenza / risultato atteso |
|---|---|---|
| 1 Clone e struttura | `git clone --branch challenge/l2 …`, tree, base/overlays/monitoring | Fork e file modificati; upstream link |
| 2 Build | Docker build frontend, inspect; mostra CI #4 | Build funzionante, digest GHCR |
| 3 Installazione | README.challenge.md: kind, secret stabili, Helm Traefik, bootstrap Argo CD e Application | Pod Ready; usare cluster preallestito se tempi stretti e spiegare procedura |
| 4 Verifiche | get pods,svc,ingress, endpointslices, configmap, SA | 1 frontend DEV, 2 PROD; no token API applicativi |
| 5 Endpoint | curl Host 200/200/404; browser catalogo/cart/checkout | Ambienti distinti; dati sintetici |
| 6 Osservabilità | log JSON, probe, targets, PromQL | 3/3 UP; traffico, errori, latenza |
| 7 Aggiornamento | modifica messaggio DEV, CI, promozione e auto sync | stesso digest DEV/PROD; se live, solo DEV |
| 8 Errore | evidenze tag inesistente in DEV (runbook B, pre-GitOps); oppure drift controllato | ErrImagePull, describe, vecchio pod Ready |
| 9 Rollback | git revert, CI, promozione, rollout status, curl | configurazione ripristinata; rollback immagine storico |
| 10 Krateo | diagramma e parametri blueprint | proposta non implementata, ownership esclusiva |
| 11 AI | caso probe e test Go errato | ipotesi, correzione, verifica, responsabilità |

Per aggiornamento live, preferire una configurazione DEV non sensibile, quindi ripristinarla con git revert e promozione. Per una prova di immagine usare un digest già validato e ripristinarlo tramite Git; non modificare direttamente il Deployment gestito. Non modificare PROD per la failure injection. Se il tempo di build è lungo, avviarla all'inizio e spiegare gli altri componenti. Evitare di mostrare contenuti Secret, credenziali, email o ID non necessari. Aprire port-forward Traefik 8080 e Prometheus 9090 prima della demo. Il browser PROD deve generare nuovi incrementi per almeno una replica; non promettere ripartizione esatta. Dimostrare anche checkout riuscito con carta di test supportata.

## Domande da preparare

- Perché Kustomize e non Helm per l'app? Riuso manifest, differenze per ambiente, no duplicazione; Helm usato per controller.
- ClusterIP vs headless? IP virtuale per traffico normale, record A per endpoint individuali nel monitoring. Prometheus contatta direttamente i pod.
- Readiness vs liveness vs startup? Idoneità al traffico, salute del processo, protezione del bootstrap. Aumentare timeout non dimostra la causa del ritardo.
- Perché digest? Identità immutabile e promozione stesso artefatto; tag può cambiare.
- Perché la pipeline salta la build? Git diff per percorso; test e rendering restano attivi. La CI non effettua deploy; Argo CD lo esegue dopo promozione.
- Perché non aggiungere RoleBinding? Nessuna necessità API dei workload; disabilitare automount; audit effettivo con impersonation e gruppi. Traefik ha permessi propri.
- Prometheus usa push o pull? Pull; Counter per processo, `rate` gestisce reset, Histogram consente media e quantile stimato.
- HTTP 500: è colpa della piattaforma? Il caso specifico era rifiuto carta simulata, identificato da log RPC. Non generalizzare a ogni 500.
- Cosa perdi al restart? Redis e TSDB perdono dati se il pod viene sostituito (emptyDir); counter si azzerano a ogni restart del processo.
- È produzione reale? No, namespace su singolo nodo; mancano HA, TLS, NetworkPolicy, storage persistente, gestione enterprise Secret e gate separati per ambiente.
- Krateo sostituisce CI? No; astrae richiesta e lifecycle, può orchestrare integrazioni; chart/schema, governance e ownership devono essere progettati.

## Matrice requisiti (traccia Challenge_L2.pdf, §§1–8)

| Requisito | Stato documentato | Evidenza |
|---|---|---|
| OSS e motivazione | Implementato | README, fork, architettura |
| Flussi e dipendenze | Analizzati | proto, env, DNS, diagrammi |
| Docker build | Validato | build locale custom-v1/v2, GHCR |
| DEV/PROD | Validato | overlay, ingress, carrelli separati |
| Deployment, Service, Ingress, ConfigMap, Secret, SA | Validato | manifest e test runtime |
| RBAC e sicurezza minima | Validato con limiti | SA, no token, auth can-i campionato; nessun ruolo aggiuntivo app |
| Pipeline build/test/validation | Validato | run #4/#5, conditional publish |
| Deploy automatico/GitOps | Validato | Argo CD auto sync, prune, self heal; promozione manuale |
| Logging, probe, metrica app | Validato | JSON, probe, Go metrics, Prometheus |
| Rollback/troubleshooting | Validato | casi A/B/C e GitOps del 15 dicembre |
| Krateo | Assessment proposto | diagramma e blueprint concettuali, nessuna PoC |
| AI | Documentato | prompt/approcci, verifica e correzioni |
| README, runbook, diagrammi | Prodotti | questo pacchetto da pubblicare sul fork |
| Demo completa da clone pulito | Da ripetere | singole attività eseguite, sequenza integrale non ancora collaudata |

Pesi indicativi della traccia: analisi L2 18%, troubleshooting 20%, architettura 12%, implementazione 15%, automazione 10%, osservabilità 8%, sicurezza 7%, Krateo 5%, AI 5%. La priorità della demo è mostrare ragionamento ed evidenze, non quantità di tool.

## Checklist prima di consegnare

- [ ] Verificare `git status --short`, `git log --oneline -5` e commit remoti.
- [ ] Confermare timeout finali email/recommendation, numero risorse e immagine effettiva.
- [ ] Controllare accessibilità del fork e GHCR da utente esterno.
- [ ] Checkout e target confermati a fine sessione; acquisire eventuale screenshot finale per la demo.
- [ ] Provare clean clone in ambiente separato (non cancellare cluster attuale).
- [ ] Leggere la sintesi Krateo e preparare la discussione sul blueprint non implementato.
- [ ] Inserire documentazione nel branch, preservando README e licenza upstream (vedi README.challenge.md).
- [ ] Verificare assenza Secret/PAT, oscurare eventuali identificativi, controllare link e diagrammi.
- [ ] Provare demo, preparare evidenze offline, inviare repository secondo istruzioni ricevute.

## Ripasso GitOps e Krateo in 90 secondi

Argo CD è un controller pull-based: il repo-server elabora Kustomize, l'application-controller confronta stato desiderato e live. Il branch `gitops/release` riceve soltanto commit promossi manualmente dopo CI; il controllo non è tecnicamente imposto. Self healing corregge drift live; pruning rimuove risorse tracciate che non sono più dichiarate. Synced non equivale a Healthy, né a test applicativo riuscito. Ingress Progressing perché Traefik ClusterIP non pubblica un indirizzo nello status; verificato HTTP 200. I Secret stabili sono fuori dal rendering GitOps, le Application sono bootstrap manuale, i Namespace protetti. Krateo aggiungerebbe il livello consumer self-service con CompositionDefinition (chart e schema), Composition (istanza) e CDC (lifecycle Helm), usando un chart di onboarding che delega il workload ad Argo CD. Non è stato installato: assessment e blueprint soddisfano la richiesta di valutazione tecnica.
