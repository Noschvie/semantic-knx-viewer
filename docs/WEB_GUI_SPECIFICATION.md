# Web-GUI-Spezifikation: Übersicht, Datenpunkte und Verlauf

> **Eingefroren (2026-12-18).** Diese deutsche Fassung wird nicht mehr
> geändert. Maßgeblich ist die englische Fassung
> [WEB_GUI_SPECIFICATION_EN.md](WEB_GUI_SPECIFICATION_EN.md); alle weiteren
> Änderungen erfolgen nur dort.

**Status:** Entwurf zur fachlichen und technischen Prüfung  
**Version:** 0.3  
**Stand:** 2026-12-18  
**Geltungsbereich:** erste lesende Version der Web-GUI (`semantic-knx-viewer`)  
**Voraussetzung:** semantic-knx-gateway ab [`v2026.12.18`](https://github.com/Noschvie/semantic-knx-gateway/releases/tag/v2026.12.18)

> Dieser Entwurf enthält die aufgenommenen Rückmeldungen zu den Review-Punkten
> sowie weiterhin offene Vorschläge. Eine Gesamtfreigabe liegt noch nicht vor.
> Implementierung und Umsetzungsplanung erfolgen erst nach der Freigabe.
> Die Backend-Voraussetzungen A1 (vollständiger Verlauf) und A5 (Status und
> Kennzahlen) sind im Gateway umgesetzt und mit `v2026.12.18` veröffentlicht.
> Die Umsetzungsplanung steht in [IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md).

**Änderungen gegenüber 0.2:**

- Ablage aus dem Gateway-Repository (Branch `docs/web-gui-specification`,
  Pfad `docs/specifications/web-gui/`) nach `semantic-knx-viewer/docs/`
  umgezogen; Verweise auf Gateway-Dateien zeigen auf den Tag `v2026.12.18`.
- A1 und A5 als umgesetzt markiert; die Vertragsvorschläge A1.1 und A5.1–A5.4
  sind durch das tatsächliche Verhalten des Gateways ersetzt (Abschnitte 4.2
  und 4.3), einschließlich der Abweichungen vom Vorschlag.
- Übergangslösungen für fehlende Gateway-Funktionen entfernt (Abschnitte 3.2,
  3.3, 3.6).
- Anmeldung: Entscheidungen aus dem Implementierungsplan übernommen (Realm nur
  per Konfiguration, Client `semantic-knx-viewer`, Rolle `knx-viewer`,
  Abmeldung auch bei Keycloak) und Ausnahme für einen Entwicklungsmodus ohne
  Anmeldung (Abschnitte 3.7, 5.1, K8).
- Betrieb: Image, Port und Registry festgelegt (Abschnitt 5.3).

**Änderungen gegenüber 0.1:**

- Neue Startseite „Overview“ (Dashboard) nach Vorbild von `phylax-syslog-viewer`
  mit Status- und Kennzahlenkacheln, Events pro Stunde (24 h), Events pro Tag
  (31 Tage) und den fünf aktivsten Datenpunkten (Abschnitt 3.2).
- Neue Seite „Service“ mit Health-Checks des Gateways (Abschnitt 3.3).
- Navigation und App-Shell mit Statusleiste wie im Syslog-Viewer (Abschnitt 3.1);
  die Datenpunktliste ist nicht mehr Startseite (D4, D10).
- Zeitzone: Container-Zeitzone statt Browser-Zeitzone, Anzeige in der
  Statusleiste (D6).
- Begriffe Datenpunkt, Zustand und Event festgelegt (Abschnitt 1.3).
- Neuer Backend-Befund A5 zu Health, Fehlersemantik und Top-Datenpunkten
  der Statistik-Endpunkte (Abschnitt 4.3); Abnahmekriterien K12–K15.

**Sprache:** Die GUI ist englischsprachig. Dieses Spezifikationsdokument wird
auf Deutsch verfasst und anschließend automatisiert ins Englische übersetzt;
es gilt bis dahin als deutschsprachige Arbeitsgrundlage. Deutsche
Benutzertexte in diesem Dokument beschreiben deren Bedeutung und sind keine
verbindlichen GUI-Strings.

## 1. Ziel und Kontext

Das bestehende Semantic KNX Gateway stellt sein semantisches Anlagenmodell,
aktuelle Datenpunktwerte und historische Telegramme über eine REST-API bereit.
Eine eigenständige, in Go implementierte Web-Anwendung soll diese Informationen
für Betreiber und technisch interessierte Anwender verständlich visualisieren.
Die Anwendung greift ausschließlich über die API auf das Gateway zu, nicht
direkt auf Datenbank, KNX-Bus oder interne JavaScript-Komponenten.

Der primäre Arbeitsablauf lautet: **Datenpunkt finden → aktuellen Zustand und
Eigenschaften prüfen → Verlauf für einen Zeitraum untersuchen**. Die
semantische Identität des Datenpunkts steht im Vordergrund; die KNX-Gruppenadresse
ist eine ergänzende technische Eigenschaft, kein eindeutiger GUI-Schlüssel.

Einstieg ist eine Übersicht, die Betriebszustand und Aktivität des Gateways
auf einen Blick zeigt; von dort führen die aktivsten Datenpunkte direkt in
die Detailansicht.

### 1.1 Ziele der ersten Version

- Datenpunkte mit bekannten und noch nicht vorhandenen aktuellen Zuständen
  auffinden und unterscheiden.
- Wert, Zeitstempel, Typ und verfügbare technische und semantische Eigenschaften
  eines Datenpunkts nachvollziehbar darstellen.
- Historische Werte für einen wählbaren Zeitraum als geeignete Visualisierung
  und zugängliche Tabelle anzeigen, einschließlich erkennbarer Einschränkungen.
- Betriebszustand des Gateways sowie die Aktivität der letzten 24 Stunden
  und 31 Tage auf einer Übersichtsseite darstellen, ohne Gesundheit oder
  Vollständigkeit vorzutäuschen.
- Auf Desktop, Tablet und Smartphone benutzbar sein.
- Backend-Fehler, fehlende Daten und unvollständige Ergebnisse klar darstellen.

### 1.2 Nicht Bestandteil

KNX-Werte schreiben oder Geräte steuern, Benutzerverwaltung im Gateway,
Alarmierung, Dashboards mit frei konfigurierbaren Widgets, Exporte, Importe,
Datenbankverwaltung, Mehranlagenbetrieb und externe Integrationen sind nicht
Teil dieser Version. Die API besitzt teilweise entsprechende Funktionen;
deren Vorhandensein begründet keinen GUI-Umfang. Eine Echtzeitgarantie oder
WebSocket-Integration ist ebenfalls nicht vorgesehen. Die fest vorgegebene
Übersicht (Abschnitt 3.2) ist kein konfigurierbares Dashboard im Sinne dieses
Ausschlusses.

### 1.3 Begriffe

| Begriff | Bedeutung | Quelle |
|---|---|---|
| Datenpunkt | Zuordnung einer Gruppenadresse zu Name, DPT und semantischem Kontext; API-Ressource unter `/datapoints` mit öffentlicher Ressourcen-ID (UUID). | `datapoint_mappings` |
| Zustand | Zuletzt bekannter Wert eines Datenpunkts. Ein Datenpunkt kann ohne Zustand existieren. | `current_state` |
| Event | Ein gespeicherter Wert bzw. ein gespeichertes Telegramm mit Zeitstempel. Kennzahlen „Events · 24 h“ und „Events pro Tag“ zählen Events, nicht Datenpunkte. | `knx_events` |

## 2. Designentscheidungen für das Review

| ID | Vorschlag | Begründung und Konsequenz |
|---|---|---|
| D1 | Eigenständiger Go-Webserver als Backend for Frontend (BFF); HTML serverseitig erzeugen, gezieltes Browser-JavaScript für Interaktion und Diagramme. | Go implementiert Anwendung und API-Client; der Browser benötigt weiterhin HTML/CSS und gegebenenfalls JavaScript. Kein Go/WASM und kein eigenständiges SPA-Framework als Voraussetzung. Konkrete Bibliotheken bleiben offen. |
| D2 | Eine konfigurierte Gateway-Instanz pro GUI-Installation; die GUI verwendet REST und einen dedizierten Gateway-OAuth-Client mit ausschließlich `read`-Scope. | Das Gateway-Token wird unabhängig vom Benutzer-Login per `client_credentials` angefordert; es ist kein aus dem Keycloak-Token abgeleitetes Benutzer-Token. Kein Browserzugriff auf Gateway-Credentials, keine schreibenden KNX-Aktionen. |
| D3 | Benutzer-Login mit Keycloak über OIDC Authorization Code + PKCE; der Go-Dienst verwaltet die Sitzung und prüft die GUI-Zugriffsberechtigung. TLS für Browser, Keycloak und Gateway. | Das Gateway sieht ausschließlich den technischen Client. Eine benutzerbezogene Autorisierung im Gateway oder ein Token-Exchange ist für die erste Version nicht vorgesehen. |
| D4 | Übersicht als Einstieg (D10); Datenpunktliste als eigene Seite, Detailansicht mit Eigenschaften und Verlauf; semantische Beziehungen nur anzeigen, wenn zuverlässig verfügbar. | Der Hauptablauf benötigt keine separate Navigationshierarchie oder Annahmen über vollständige ETS-Zuordnungen. |
| D5 | Standardaktualisierung durch REST-Polling alle 30 Sekunden, nur bei sichtbarer Seite; manuelle Aktualisierung jederzeit. | Einfaches Modell ohne WebSocket-Abhängigkeit; Werte sind Momentaufnahmen, keine Echtzeitgarantie. Polling-Intervall ist betrieblich konfigurierbar. |
| D6 | Englisch als GUI-Sprache; alle Zeiten in der Zeitzone des Containers (Umgebungsvariable `TZ`, IANA-Name, Standard `UTC`), wie bei `phylax-syslog-viewer`. Die Statusleiste nennt die Zeitzone samt aktuellem UTC-Offset, z. B. „times in Europe/Vienna (UTC+01:00)“. | Einheitliche Zeitbasis für alle Benutzer, für Tagesgrenzen der Übersicht und für Zeitraumeingaben; keine Abhängigkeit von Browser-Einstellungen. Ein unbekannter `TZ`-Wert verhindert den Start mit verständlicher Meldung. Datums- und Zahlenformat folgen einem festen englischen Format. Ein Sprach- oder Zeitzonenwechsel in der GUI ist nicht Teil der ersten Version. Die Spezifikation bleibt zunächst deutsch und wird automatisiert übersetzt. |
| D7 | Die GUI richtet sich nach den GUI-Richtlinien und etablierten Gestaltungsmustern von `phylax-syslog-viewer`, statt ein eigenes Designsystem zu erfinden. | Gestaltung, Komponenten und Interaktionsmuster werden nach Prüfung der Vorlage übernommen, soweit sie zum Funktionsumfang passen; Abweichungen sind zu begründen. Barrierefreiheit bleibt eine Anforderung. |
| D8 | Verlauf standardmäßig letzte 24 Stunden; Zeiträume bis zu einem Kalendermonat einschließlich freiem Zeitraum über `history-events` (A1, Abschnitt 4.2). | Verhindert, dass eine leere oder abgeschnittene Antwort als vollständige Historie präsentiert wird: Der Endpunkt filtert im angefragten Zeitraum und blättert vollständig. |
| D9 | Docker-Container `ghcr.io/noschvie/semantic-knx-viewer`; Images für `linux/amd64` und `linux/arm64` über GitHub Actions, Workflows nach Vorbild von `phylax-syslog-service`. | Betriebs- und Veröffentlichungsmodell sind festgelegt (Abschnitt 5.3). |
| D10 | Startseite ist eine fest vorgegebene Übersicht analog zur Overview des Syslog-Viewers: vier Status-/Kennzahlenkacheln, Events pro Stunde (24 h), Events pro Tag (31 Tage), Top 5 Datenpunkte (24 h); dazu eine Seite „Service“ mit Health-Checks. | Gleiche Bedienlogik wie im Syslog-Viewer. Die Übersicht zeigt nur Aggregate aus den Statistik-Endpunkten; Statusanzeige und Fehlersemantik beruhen auf A5 (Abschnitt 4.3). |
| D11 | Kennzahlen werden im Go-Dienst für alle Sitzungen gemeinsam zwischengespeichert; Diagramme serverseitig als SVG ohne Diagrammbibliothek, jeweils mit Tabellenalternative. | Begrenzt die Last aufwendiger Zählabfragen bei bis zu fünf Benutzern und 30-s-Polling (D5); übernimmt das Diagrammprinzip des Syslog-Viewers. |

## 3. Informationsarchitektur und Interaktion

### 3.1 Navigation und App-Shell

Die App-Shell folgt `phylax-syslog-viewer` (D7): Kopfleiste mit Marke
(Link zur Übersicht), Hauptnavigation, Benutzermenü und Statusleiste am
unteren Rand.

| Element | Inhalt |
|---|---|
| Hauptnavigation | **Overview** (Startseite), **Datapoints**, **Service**; der aktive Eintrag ist mit `aria-current="page"` gekennzeichnet. Auf Telefonen Kopfzeile mit Menüschaltfläche und Navigationsschublade wie im Syslog-Viewer. |
| Benutzermenü | Name bzw. Initialen, Rolle, Theme-Auswahl (hell/dunkel/automatisch), Abmelden. |
| Breadcrumbs | Nur ab der dritten Ebene: `Datapoints / <Name>` auf der Detailseite. Der erste Eintrag stellt Suche und Seite der Liste wieder her. |
| Kennzeichnung | Hinweis „Read-only“ im Seitenkopf wie im Syslog-Viewer. |
| Statusleiste | Gateway-Status (Punkt plus Text, Abschnitt 3.3), Datenbank-Status (Punkt plus Text), Zeitzonenhinweis gemäß D6, Version der GUI. Status nie allein über Farbe. Details zu einem Status sind als sichtbarer Text erreichbar, nicht nur per Tooltip. |

### 3.2 Übersicht (Dashboard)

Die Übersicht ist die Startseite. Aufbau wie die Overview des Syslog-Viewers:
eine Reihe Status- und Kennzahlenkacheln, darunter drei Panels.

**Kacheln:**

| Kachel | Anzeige | Quelle |
|---|---|---|
| Gateway | Gesamtstatus „Healthy“, „Degraded“, „Down“ oder „Unknown“ gemäß Abschnitt 3.3; Link zur Seite „Service“. | Health-Endpunkt gemäß A5.1 |
| Events · 24 h | Anzahl der gespeicherten Events in den letzten 24 Stunden. | `GET /api/v2/stats/events?hours=24` → `summary.total_events` |
| Datapoints | „mit Zustand / gesamt“, z. B. „412 / 438“, analog zu „Hosts 6 / 6“ im Syslog-Viewer; Link zur Seite „Datapoints“. | `GET /api/v2/stats` → `counts.states` / `counts.datapointMappings` |
| Database | Datenbankgröße wie vom Gateway geliefert; zusätzlich der Zeitpunkt des ältesten gespeicherten Events. | `GET /api/v2/stats` → `database.size`, `eventRange.firstEventISO` |

**Panels:**

1. **Last 24 hours — Events per hour:** Balkendiagramm über 24 Stundenbuckets,
   die aktuelle angebrochene Stunde eingeschlossen und als solche
   gekennzeichnet. Quelle `stats/events?hours=24` → `hourly[]`. Eine Stunde
   ohne Eintrag im Ergebnis innerhalb des erfassten Zeitraums ist eine echte
   Null.
2. **Last 31 days — Events per day:** Balkendiagramm über den heutigen und die
   30 vorangegangenen Kalendertage in der Container-Zeitzone (D6). Der
   Go-Dienst fragt `stats/events` mit so vielen Stunden ab, dass der Beginn
   des ältesten Tages abgedeckt ist (30 volle Tage, also 720 Stunden bzw.
   719 oder 721 bei Zeitumstellung, zuzüglich der angebrochenen Stunden des
   heutigen Tages), und summiert die Stundenbuckets je
   Kalendertag. Tage vor dem ältesten gespeicherten Event (`eventRange`)
   werden als „No data“ dargestellt, nicht als 0. Der heutige Tag ist als
   angebrochen gekennzeichnet. Hat die Container-Zeitzone einen Offset, der
   kein Vielfaches einer Stunde ist, sind Tagesgrenzen aus Stundenbuckets nicht
   exakt; die GUI kennzeichnet das Diagramm dann als „approximate“ (A5.4 ist
   im Gateway nicht umgesetzt).
3. **Last 24 hours — Most active datapoints:** die fünf Datenpunkte mit den
   meisten Events, absteigend. Je Zeile: Name (Fallback Gruppenadresse),
   Gruppenadresse in Monospace, Anzahl der Events, aktueller Wert mit Einheit
   nur bei verlässlich bekannter Einheit. Die Zeile verlinkt auf die
   Detailansicht über die öffentliche Ressourcen-ID. Quelle
   `GET /api/v2/stats/top-active?hours=24&limit=5` (Feld `id`, A5.3). Hat ein
   Eintrag keine Ressourcen-ID (`id: null`, Events ohne eindeutig zuordenbaren
   Datenpunkt), wird er ohne Link angezeigt, aber nicht weggelassen.

Beide Diagramme bieten „Show as table“ mit denselben Werten (K7). Die
Legende unterscheidet „Events“ und „No data“; eine Aufschlüsselung nach
Ereignistyp ist nicht Teil der ersten Version.

**Aktualisierung und Zwischenspeicher:** Die Seite aktualisiert sich gemäß D5.
Der Go-Dienst hält die Kennzahlen gemeinsam für alle Sitzungen vor (D11):
Kacheln, Top 5 und Stundendiagramm höchstens 60 Sekunden alt,
Tagesdiagramm höchstens 15 Minuten. Pro Kachel bzw. Panel ist der Zeitpunkt
des zugrunde liegenden Abrufs erkennbar. Gleichzeitige Anfragen lösen
höchstens einen Abruf je Kennzahl beim Gateway aus. Die Werte sind
betrieblich konfigurierbar.

**Fehler:** Fehler betreffen nur die jeweilige Kachel bzw. das jeweilige Panel
(Abschnitt 3.7). Das Gateway meldet Datenbankfehler der Statistik-Endpunkte als
`500` mit `errors[]` (A5.2); ein leeres Ergebnis bedeutet „keine Events“.

### 3.3 Service

Die Seite „Service“ entspricht der Service-Seite des Syslog-Viewers: eine
Statuskachel und ein Panel „Health checks“ mit je einer Zeile pro Prüfung
(Statuspunkt, Name in Monospace, kurzer Befund als Text).

| Prüfung | Bedeutung | Quelle |
|---|---|---|
| `api` | Gateway-API von der GUI aus erreichbar und Token gültig. | eigener Abruf des Go-Dienstes |
| `database` | Datenbank des Gateways erreichbar. | `GET /api/v2/health` → Prüfung `database` |
| `knx` | KNXnet/IP-Verbindung (Tunnel bzw. Routing) aufgebaut; `warn` bei `KNX_DISABLED=true`. | `GET /api/v2/health` → Prüfung `knx` |
| `semantic` | Semantische Schicht geladen. | `GET /api/v2/health` → Prüfung `semantic` |
| `last-event` | Alter des jüngsten gespeicherten Events, Warnung ab einem konfigurierbaren Schwellwert (Standard 60 Minuten, da ein ruhiger Bus nachts plausibel ist). | `GET /api/v2/stats` → `eventRange.lastEventISO` |

Die Prüfungen `database`, `knx` und `semantic` übernimmt die GUI mit Status
(`ok`, `warn`, `error`) und Befund unverändert aus dem Gateway; `api` und
`last-event` ermittelt sie selbst.

Darunter allgemeine Angaben, soweit geliefert: Gateway-Version (`version` aus
`GET /api/v2/health`), Zeitraum der
gespeicherten Events (ältestes und jüngstes Event), Anzahl Datenpunkte,
Zustände und Events gesamt.

**Gesamtstatus** (Kachel auf Übersicht und Service, Statusleiste):

| Status | Bedingung |
|---|---|
| Healthy | Alle Prüfungen in Ordnung. |
| Degraded | API erreichbar, aber mindestens eine Prüfung außer `api` und `database` nicht in Ordnung, z. B. KNX-Verbindung getrennt oder letztes Event älter als der Schwellwert. |
| Down | API nicht erreichbar, Authentifizierung am Gateway dauerhaft fehlgeschlagen oder Datenbank nicht erreichbar. |
| Unknown | Status nicht ermittelbar, z. B. weil `GET /api/v2/health` mit einem Fehler antwortet oder ein älteres Gateway den Endpunkt nicht kennt. Nie als „Healthy“ darstellen. |

Grundlage ist `GET /api/v2/health` (A5.1). Der schlanke Endpunkt `GET /health`
dient nur dem Docker-Healthcheck des Gateways und liefert unabhängig vom
tatsächlichen Zustand `ok`; er wird für den Status nicht verwendet. Der
Gesamtstatus des Gateways (`healthy`, `degraded`, `down`) und der Status der GUI
folgen denselben Regeln; die GUI ergänzt ihn um `api` und `last-event`.

### 3.4 Datenpunktübersicht

Die Seite „Datapoints“ enthält einen Seitentitel, einen sichtbaren Status der letzten
erfolgreichen Aktualisierung, eine Suche, eine manuelle Aktualisierung und eine
Liste bzw. Tabelle der Datenpunkte. Jede Zeile enthält, soweit vorhanden:

| Element | Anzeige |
|---|---|
| Name | `attributes.title`; sonst technische ID als Fallback |
| Aktueller Wert | sicher formatierter Wert einschließlich Einheit nur bei verlässlich bekannter Einheit |
| Letzte Wertaktualisierung | `attributes.timestamp` mit Zeitzonenangabe; sonst „Kein aktueller Wert“ |
| Typ | DPT aus `meta.dpt`, falls vorhanden |
| Gruppenadresse | lesbare Adresse aus `meta.ga`, falls vorhanden |

Ein Klick bzw. Tastaturaktivierung öffnet die Detailansicht über die
API-Ressourcen-ID. Der Browser-Zurück-Button stellt die vorherigen Such- und
Seitenparameter wieder her. Auf kleinen Bildschirmen wird die Tabelle ohne
Informationsverlust als Kartenliste oder horizontal scrollbar dargestellt.

**Suche:** Teilzeichenkette, ohne Unterscheidung der Groß-/Kleinschreibung,
über Name, `meta.ga`, DPT und Ressourcen-ID. Sie gilt für die gesamte
Datenpunktmenge, nicht nur für die sichtbare Seite. Da der aktuelle API-Filter
keine allgemeine Teilzeichenkettensuche anbietet, lädt der Go-Dienst für diesen
Vorschlag sämtliche API-Seiten und filtert danach; er signalisiert Ladefortschritt
und zeigt bei fehlgeschlagener oder begrenzter Erfassung ausdrücklich
„Suchergebnisse möglicherweise unvollständig“ statt „keine Treffer“.
Seitengröße in der GUI: standardmäßig 50, mit Vor-/Zurück-Navigation und
Trefferzahl, sofern vollständig ermittelbar. Die GUI-Paginierung erfolgt nach
der Suche. Bei gleichzeitig veränderlicher Datenbasis ist ein konsistenter
Snapshot durch die API nicht garantiert; Aktualisierung und mögliche
Unvollständigkeit sind sichtbar zu machen.

### 3.5 Datenpunktdetail

Ein Breadcrumb führt zurück zur Datenpunktliste. Der Seitenkopf zeigt Name, aktuellen
Wert und Zeitstempel sowie den Aktualisierungsstatus. Darunter:

1. **Eigenschaften:** Ressourcen-ID, interne Datenpunkt-ID, Gruppenadresse,
   DPT, `datapointType`, `valueType`, `readable` und `writable`, soweit von
   der API geliefert. Fehlendes wird als „Nicht verfügbar“ gekennzeichnet.
   `writable` ist eine API-Eigenschaft, kein Schalter und keine Zusicherung,
   dass ein physischer Schreibvorgang möglich ist.
2. **Semantischer Kontext:** vorhandene und zuverlässig auflösbare Geräte-,
   Funktions- und Standortzuordnungen. Bei fehlender oder nicht auflösbarer
   Beziehung „Zuordnung nicht verfügbar“ anzeigen; keine Zuordnung aus
   Gruppenadressen oder Namen erfinden.
3. **Verlauf:** Zeitraumsteuerung, Diagramm bzw. typgerechter Ersatz und
   Ereignistabelle gemäß Abschnitt 3.6.

Die Detailansicht ist per URL mit Ressourcen-ID direkt aufrufbar. Ein nicht
existierender Datenpunkt wird als solcher angezeigt und bietet einen Rückweg
zur Datenpunktliste.

### 3.6 Verlauf

Die Ansicht bietet „24 Stunden“, „7 Tage“,
„1 Monat“ und einen frei wählbaren Start-/Endzeitpunkt bis maximal einem
Kalendermonat. Längere Bereiche werden mit einer verständlichen
Validierungsmeldung abgelehnt, nicht still gekürzt. Start und Ende sind
in der Container-Zeitzone (D6) einzugeben und für die API als eindeutige
RFC-3339-Zeitpunkte mit Offset bzw. UTC zu übertragen. Das Intervall ist
`[Start, Ende)`; Start muss vor Ende liegen. Die umgerechneten absoluten
Zeitpunkte sind bei der Anzeige nachvollziehbar; mehrdeutige oder nicht
existierende lokale Zeiten beim Sommerzeitwechsel dürfen nicht stillschweigend
interpretiert werden.

Die Zeitspanne begrenzt die Ereignismenge nicht allein: Sie hängt von der
Telegrammrate, rückwirkenden Importen und der Speicherung ab. Beispiel: Ein
Ereignis pro Minute ergibt in 30 Tagen etwa 43.200 Ereignisse pro Datenpunkt,
ein Ereignis pro Sekunde etwa 2.592.000. Eine belastbare Obergrenze oder
Performance-Zusage lässt sich ohne Angaben zur Ereignisrate nicht ableiten.
Auch für einen Monat sind daher vollständige, begrenzte Seiten und ein
sichtbarer Hinweis auf partielle Ergebnisse erforderlich; die Gesamtmenge
darf nicht still abgeschnitten werden.

- **Numerische DPTs:** Zeitachse mit Werten, Punkten und verbindender
  Treppendarstellung; keine interpolierten Messwerte als Beobachtungen
  ausgeben. Achse und Tooltip enthalten die Einheit nur, wenn diese zuverlässig
  bekannt ist. Numerische Konvertierung nur bei bekannt numerischem DPT und
  vollständig gültigem, endlichem Wert; keine Umdeutung beliebiger Strings.
- **Binäre DPTs:** zeitliche Zustandsdarstellung bzw. Treppendiagramm;
  Beschriftung nur bei gesicherter Bedeutung, sonst Originalwert.
- **Text, Objekte, unbekannte oder gemischte Typen:** Tabelle statt eines
  irreführenden numerischen Diagramms. `valueType: object` kann ein Array
  oder ein JSON-kodierter String sein; unparsebare Werte bleiben als
  Originaltext sichtbar. Null ist kein Nullwert und keine „0“.
- Tabelle: Zeitstempel und Originalwert, optional historische DPT-Information,
  falls von der API geliefert. Alle Werte bleiben auch ohne Maus und ohne
  Diagramm nutzbar. DPT-Wechsel dürfen nicht still mit dem aktuellen DPT
  interpretiert werden; bei fehlender historischer Typinformation ist die
  Interpretation als unsicher zu kennzeichnen.
- Leerer Zeitraum bedeutet nur „Keine Ereignisse für diesen Zeitraum“, wenn
  die Abfrage vollständig und erfolgreich war. Bei nicht nachgewiesener
  Vollständigkeit bzw. begrenzter Erfassung stattdessen einen deutlichen
  Hinweis anzeigen. Keine erfundenen Daten, keine implizite Aggregation.

Die GUI darf Werte für ein Diagramm nur dann reduzieren oder aggregieren, wenn
Verfahren und Umfang sichtbar sind und die vollständige Tabelle weiterhin
erreichbar ist. Für diese Version ist keine serverseitige Aggregation
vorausgesetzt. Vollständig navigierbare Historien auch bei vielen Ereignissen
liefert `history-events` (Abschnitt 4.2).

**Übliche DPTs und Einheiten:** Die erste Version soll häufig verwendete
Typen und ihre Einheiten lesbar darstellen, soweit das Backend Wert und DPT
verlässlich liefert. Als Ausgangspunkt für die noch zu bestätigende
Unterstützungsmatrix dienen Schalten/Zustand (`1.x`), Skalierung (`5.001`,
Prozent), Temperatur (`9.001`, °C), Beleuchtungsstärke (`9.004`, lx) und
relative Luftfeuchte (`9.007`, %). Die Liste ist ein Vorschlag, keine
vollständige Zusicherung für alle Untertypen oder Backend-Decoder. Für
unbekannte oder nicht eindeutig zuordenbare DPTs/Einheiten gilt die
Originalwert-Darstellung ohne erfundene Einheit; verbindliche Auswahl und
Behandlung historischer DPT-Wechsel sind noch festzulegen.

### 3.7 Zustände und Fehlermeldungen

| Situation | Verhalten |
|---|---|
| Initiales Laden / Aktualisierung | Ladezustand bzw. Aktualisierungsanzeige; vorhandene Daten bleiben sichtbar, wenn eindeutig als älter gekennzeichnet. |
| Keine Datenpunkte / keine Suchtreffer | Unterschiedliche, verständliche Leerzustände; keine Treffer nur nach vollständiger Suche. |
| Kein aktueller Zustand | Wert und Zeit als nicht vorhanden markieren; nicht als offline oder defekt interpretieren. |
| Historie unvollständig oder nicht verfügbar | Betroffenen Zeitraum und Einschränkung nennen; keine Vollständigkeit behaupten. |
| Keine GUI-Sitzung / Sitzung abgelaufen | Anmeldung über Keycloak anbieten bzw. erneut starten; geschützte Inhalte bleiben unzugänglich. |
| GUI-Berechtigung fehlt / Keycloak nicht verfügbar | Zugriff verweigern bzw. verständlichen Anmeldefehler anzeigen; kein Rückfall auf anonymen Zugriff. Einzige Ausnahme ist der ausdrücklich konfigurierte Entwicklungsmodus ohne Anmeldung (Abschnitt 5.1). |
| 401 / 403 vom Gateway | Server erneuert bei 401 einmalig das Token und wiederholt sichere Leseanfragen; bei erneutem Fehler bzw. 403 verständlicher Berechtigungsfehler. Keine Secrets ausgeben. |
| 404 | Datenpunkt nicht gefunden; Rückweg zur Datenpunktliste. |
| Kennzahl bzw. Health nicht verfügbar | Betroffene Kachel bzw. betroffenes Panel zeigt „Not available“ mit Zeitpunkt des letzten erfolgreichen Abrufs; andere Kacheln bleiben nutzbar. Kein Ersatzwert 0. |
| 429 / 5xx / Netzwerkfehler | Verständlicher Fehler mit manueller Wiederholung; letztes erfolgreiches Laden als Zeitpunkt anzeigen, keine endlose schnelle Wiederholung. |
| Teile der Detailansicht nicht verfügbar | Fehler auf betroffenen Bereich beschränken; andere verlässliche Informationen erhalten. |

Bei erneuter Sichtbarkeit des Browser-Tabs wird aktualisiert. Eine ausbleibende
Aktualisierung wird anhand des letzten erfolgreichen Abrufs angezeigt; das
Alter des Datenpunktwerts selbst ist davon getrennt. Weder ein alter
Zeitstempel noch eine erfolgreiche API-Antwort beweist die KNX-Verbindung.

## 4. API-Vertrag und Projektbefund

### 4.1 Bestehende Schnittstellen

Die implementierten Routen unter [`src/api`](https://github.com/Noschvie/semantic-knx-gateway/tree/v2026.12.18/src/api) sind maßgeblich für den Ist-Befund;
die [OpenAPI-Datei des Gateways](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/docs/knxiot_api_openapi.yaml) beschreibt
den Standard und die für die GUI relevanten Vendor-Erweiterungen (u. a.
`history-events`). Insbesondere
nennt sie als Standard-Basispfad `api/v1`, während das Gateway derzeit
`/api/v2` verwendet. API-Basis und OAuth-Ursprung sind konfigurierbar;
derzeit ist der Token-Endpunkt `/oauth/access`.

| GUI-Bedarf | Aktueller Endpunkt | Befund |
|---|---|---|
| Liste und aktueller Zustand | `GET /api/v2/datapoints` | JSON:API `data` und `meta.collection`; `page[number]` nullbasiert, `page[size]` max. 1000. Umfasst Mappings ohne aktuellen Zustand. Exakte Filter u. a. für GA, Standort und Gerät; keine allgemeine Teiltextsuche. |
| Detail | `GET /api/v2/datapoints/{id}` | `id` aus der Liste verwenden. Wert und Metadaten unter `attributes` bzw. `meta`; `meta.hasCurrentState` unterscheidet fehlenden Zustand. |
| Verlauf | `GET /api/v2/datapoints/{id}/history-events` | Vendor-Erweiterung für die GUI (A1, Abschnitt 4.2): `[start, end)`, aufsteigend, Cursor-Paging. |
| Verlauf (Standard) | `GET /api/v2/datapoints/{id}/timeseries` | JSON:API; filtert `filter[timestamp][ge/le/gt/lt]` und paginiert seit [#88](https://github.com/Noschvie/semantic-knx-gateway/issues/88) in SQL statt in einem festen 24-Stunden-Fenster. Für die GUI nicht verwendet, da ohne stabile Fortsetzung bei gleichzeitig eintreffenden Events. |
| Alternativer Verlauf | `GET /api/v2/datapoints/{id}/history` | Vendor-Erweiterung mit `startTime`, `endTime`, `limit`; ruft die Daten direkt mit der übergebenen internen Datenpunkt-ID ab und löst die Ressourcen-UUID nicht wie `timeseries` auf. Kein Ersatz ohne geprüften Vertrag zu Identität und Vollständigkeit. |
| Beziehungen | `GET /api/v2/locations`, `/devices`, `/functions` sowie implementierte Unterrouten | Semantische Beziehungen sind nicht vollständig aufgelöst. Die Implementierung liefert zum Teil Links mit `/api/v1`; nicht blind als verlässliche `/api/v2`-URLs übernehmen. |
| Token | `POST /oauth/access` | `client_credentials`; Token und Secret bleiben ausschließlich im Go-Dienst. |
| Gateway-Status | `GET /api/v2/health` | Vendor-Erweiterung, `read` (A5.1, Abschnitt 4.3). `GET /health` bleibt der schlanke Docker-Healthcheck ohne Prüfungen. |
| Datenbank-Status | `GET /api/v2/database/health` | Ohne Authentifizierung; 200 bzw. 503 je nach Erreichbarkeit der Datenbank. |
| Kennzahlen gesamt | `GET /api/v2/stats` | Vendor-Erweiterung, `read`. `counts` (Events, Zustände, Datenpunkt-Mappings, semantische Ressourcen), `eventRange`, `topGroupAddresses` (24 h), `database.size` als formatierter Text. Zählt `knx_events` vollständig; nur mit Zwischenspeicher (D11) abfragen. |
| Events je Zeitraum | `GET /api/v2/stats/events?hours=n` | Vendor-Erweiterung, `read`; `hours` 1–8760. `summary.total_events` und `hourly[]` als UTC-Stundenbuckets, absteigend, nur Stunden mit Events. Datenbankfehler als `500` (A5.2). |
| Aktivste Datenpunkte | `GET /api/v2/stats/top-active?hours=n&limit=m` | Vendor-Erweiterung, `read`. Liefert `id` (öffentliche Ressourcen-ID oder `null`), `ga`, interne `datapointId`, `eventCount`, `currentValue`, `datapointName`, `dpt` (A5.3). |

Bei normalen API-Aufrufen `Accept: application/vnd.api+json` verwenden.
Vendor-Erweiterungen können andere Antwortstrukturen haben; nicht alle
Antworten sind trotz Content-Type JSON:API-Objekte. Fehler können als
`errors[]` oder bei Erweiterungen anders strukturiert sein. ISO-Zeitstempel
für Verarbeitung bevorzugen; lokale Anzeige unabhängig vom vom Backend ggf.
mitgelieferten formatierten Zeittext erzeugen.

**Wertmodell:** Auch numerische und boolesche Werte werden vom Gateway häufig
als Strings mit `valueType: string` ausgegeben. Einheiten sind im
Datenpunkt-Response nicht generell als Feld zugesichert. `readable` und
`writable` können im Transformationscode Standardwerte sein. Ein
`knx:dptAtCapture` wird nur optional geliefert; sein Fehlen belegt nicht,
dass sich der DPT nie geändert hat.

### 4.2 A1: Historie und Vollständigkeit — umgesetzt

Umgesetzt im Gateway mit [#83](https://github.com/Noschvie/semantic-knx-gateway/issues/83) über
[#88](https://github.com/Noschvie/semantic-knx-gateway/issues/88) (`timeseries` filtert und paginiert in SQL),
[#89](https://github.com/Noschvie/semantic-knx-gateway/pull/89) (neuer Endpunkt `history-events`),
[#90](https://github.com/Noschvie/semantic-knx-gateway/issues/90) / [#94](https://github.com/Noschvie/semantic-knx-gateway/pull/94) (doppelter Schlüssel aus
Zeitstempel und Gruppenadresse wird beim Speichern übersprungen statt als
Fehler behandelt) und [#93](https://github.com/Noschvie/semantic-knx-gateway/pull/93) (OpenAPI-Dokumentation);
veröffentlicht mit `v2026.12.18`. Maßgeblich ist die
[OpenAPI-Datei](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/docs/knxiot_api_openapi.yaml) des Gateways; dieser
Abschnitt fasst das für die GUI relevante Verhalten zusammen.

```http
GET /api/v2/datapoints/{id}/history-events?start=2026-12-01T00%3A00%3A00Z&end=2026-12-02T00%3A00%3A00Z&limit=500
Accept: application/vnd.api+json
Authorization: Bearer <read-token>
```

| Parameter | Verhalten |
|---|---|
| `{id}` | Öffentliche Ressourcen-ID aus `GET /datapoints`. Events unter der synthetischen Runtime-ID der Gruppenadresse (vor dem Laden des Mappings gespeichert) werden einbezogen. Die Historie hängt nicht vom aktuellen Zustand ab. |
| `start`, `end` | Pflicht, RFC 3339 mit Zeitzonenoffset, `start < end`; halb offenes Intervall `[start, end)`. Gefiltert wird vor dem Limit. |
| `limit` | Events pro Seite, Standard 500, zulässig 1–1000; außerhalb des Bereichs `400`. Keine Obergrenze für die Gesamtzahl. |
| `cursor` | Undurchsichtiger Wert aus `meta.page.nextCursor`. Gebunden an ID, `start`, `end` und `limit`; abweichende oder ungültige Cursor ergeben `400`. |

**Antwort:** `meta.query` mit `datapointId`, `start`, `end` und `asOf`;
`meta.page` mit `limit`, `returned` und `nextCursor` (`null` auf der letzten
Seite). `data` enthält Ressourcen vom Typ `history-event` mit stabiler `id`,
`attributes.timestamp`, `value`, `valueType` (`boolean`, `number`, `string`
oder `null`) und `dptAtCapture`, sowie `meta.ga` und `meta.imported`.
Reihenfolge: Zeitstempel aufsteigend, bei Gleichstand nach Gruppenadresse.

**Semantik für die GUI:**

- `data` enthält nur gespeicherte Events, ohne Interpolation, Aggregation oder
  Umdeutung in den aktuellen DPT. Ein leerer Zeitraum ergibt `data: []` und
  `nextCursor: null`; erst dann gilt „Keine Ereignisse für diesen Zeitraum“.
- Bei aus knx-lens importierten Events ist `dptAtCapture` `null` und
  `meta.imported` `true`, weil der beim Import gespeicherte DPT nicht der der
  Aufzeichnung sein muss. Die GUI kennzeichnet deren Interpretation als
  unsicher (Abschnitt 3.6).
- Fehler: `400` (Parameter, Cursor), `401`/`403`, `404` (unbekannte ID), `500`.
- Bekannte Einschränkung der Speicherung: Zwei Telegramme derselben
  Gruppenadresse in derselben Millisekunde ergeben nur ein gespeichertes Event
  (das erste); das Gateway protokolliert dies als Warnung. Der aktuelle Zustand
  ist davon nicht betroffen.

**Abweichungen vom Vorschlag A1.1 (Version 0.2):**

- Statt eines vollständigen Snapshots friert die erste Anfrage nur die obere
  Grenze ein: `asOf = min(end, Zeitpunkt der ersten Anfrage)`. Später
  eintreffende Telegramme verschieben, verdoppeln oder überspringen daher
  keine Seiten. Rückdatierte Importe und Löschungen innerhalb des Zeitraums
  während des Blätterns können das Ergebnis dagegen noch verändern.
- Cursor laufen nicht ab; es gibt kein `410 Gone`.
- Die GUI zeigt bei einem Durchlauf über mehrere Seiten den Zeitpunkt `asOf` an
  und behauptet keine Vollständigkeit gegenüber gleichzeitigen Importen oder
  Löschungen. Bei Bedarf startet der Benutzer den Durchlauf neu.

### 4.3 A5: Status und Kennzahlen — umgesetzt

Umgesetzt im Gateway mit [#98](https://github.com/Noschvie/semantic-knx-gateway/issues/98) über [#99](https://github.com/Noschvie/semantic-knx-gateway/pull/99);
veröffentlicht mit `v2026.12.18`.

**A5.1 — Health mit Einzelprüfungen:** `GET /api/v2/health` (Vendor-Erweiterung,
`read`) antwortet immer mit `200`, auch wenn eine Prüfung fehlschlägt:

```json
{
  "status": "degraded",
  "timestamp": "2026-12-18T07:30:00.000Z",
  "version": "2026.12.18",
  "checks": [
    { "name": "database", "status": "ok",    "detail": "connected" },
    { "name": "knx",      "status": "error", "detail": "tunnel disconnected since 2026-12-18T07:12:04.000Z" },
    { "name": "semantic", "status": "ok",    "detail": "loaded" }
  ]
}
```

- Prüfungsstatus `ok`, `warn` oder `error`. Gesamtstatus `down`, wenn die
  Datenbank nicht erreichbar ist, sonst `healthy`, wenn alle Prüfungen `ok`
  sind, sonst `degraded`.
- Die Datenbankprüfung bricht nach 3 Sekunden ab; solange eine Prüfung noch
  läuft, startet keine weitere, der Befund lautet dann `unresponsive`.
- `detail` ist ein fester Text ohne Fehlermeldungen, Hosts oder Zugangsdaten.
- `version` stammt aus der `package.json` des Gateways.

**A5.2 — Fehler statt Nullwerte:** `GET /api/v2/stats`, `/stats/events`,
`/stats/states` und `/stats/top-active` antworten bei Datenbankfehlern mit
`500` und `errors[]`; ein leeres Ergebnis bedeutet ausschließlich „keine
Events“.

**A5.3 — Top-Datenpunkte mit öffentlicher ID:** `stats/top-active` zählt je
Datenpunkt. Events werden zuerst über ihre Datenpunkt-ID, sonst über die
Gruppenadresse einem Datenpunkt zugeordnet, letzteres nur, wenn genau ein
Mapping diese Adresse hat. Jeder Eintrag enthält `id` (öffentliche
Ressourcen-ID) oder `null`, wenn sich die Events keinem Datenpunkt der
REST-API zuordnen lassen.

**A5.4 — Tagesbuckets in einer Zeitzone:** nicht umgesetzt (optional). Die GUI
summiert die UTC-Stundenbuckets selbst (Abschnitt 3.2).

**Bekannte Einschränkung:** Ohne TTL-Datei antwortet das Gateway auf alle
Anfragen einschließlich `/oauth/access` und `/api/v2/health` mit `503`; die GUI
zeigt dann „Down“. Verfolgt in [#101](https://github.com/Noschvie/semantic-knx-gateway/issues/101).

### 4.4 Weitere Integrationsrisiken

- **A2 — Beziehungen:** Die transformierten Datenpunkt-Links und Teile der
  Funktions-/Gerätelinks weichen vom tatsächlichen Mount-Pfad ab; einige in
  der OpenAPI beschriebene Beziehungen sind nicht als entsprechende Routen
  implementiert. Die GUI beschränkt sich in dieser Version auf nachweislich
  durch das Backend auflösbare Zuordnungen; eine Backend-Erweiterung für
  semantische Beziehungen ist nicht Voraussetzung.
- **A3 — Suche und Last:** Das Backend baut die Datenpunktmenge bereits vor
  seiner Paginierung auf. Alle Seiten für eine vollständige Teiltextsuche zu
  laden kann bei großen Installationen und mehreren Clients teuer werden.
  Die Teiltextsuche ohne neue Backend-Unterstützung ist akzeptiert; ausgelegt
  wird für bis zu fünf gleichzeitige Benutzer. Caching und Ressourcenbedarf
  sind noch zu klären; ein abgebrochener Scan darf nicht als vollständiges
  Ergebnis erscheinen.
- **A4 — Deployment-Spezifikation:** Die OpenAPI-Quelle im Repository liegt
  unter `docs`, während der Code einen Pfad neben `rest-api.js` lädt. Die
  Verfügbarkeit der ausgelieferten OpenAPI-Dokumentation ist vor einer
  automatischen Clientgenerierung zu prüfen; der GUI-Vertrag beruht nicht auf
  der Annahme, dass `/api/v2/openapi.json` in jedem Deployment verfügbar ist.

## 5. Architektur, Sicherheit und Betrieb

```text
Browser ── HTTPS ──► Keycloak (OIDC-Login)
   │                     ▲
   │ HTTPS               │ HTTPS; Code-Austausch / OIDC
   ▼                     │
Go-Web-GUI (Sitzung / Autorisierung / API-Client)
   │ HTTPS; eigenes Gateway-Token via client_credentials, read
   ▼
Semantic KNX Gateway REST API
```

### 5.1 Anmeldung und Backend-Zugriff

Die Anmeldung wird aus `phylax-syslog-viewer` übernommen und angepasst
(Implementierungsplan, Phase 2). Festgelegt sind:

- **Realm** nur über die Konfiguration (`OIDC_ISSUER_URL`), nie im Code;
  Beispiele verwenden den neutralen Realm `home`
  (`https://auth.example.com/realms/home`).
- **Client** `semantic-knx-viewer` (vertraulich) und **Client-Rolle**
  `knx-viewer` als Standardwerte, überschreibbar mit `OIDC_CLIENT_ID` und
  `OIDC_REQUIRED_ROLE`.
- **Abmelden** beendet die lokale Sitzung und meldet auch bei Keycloak ab
  (RP-initiated Logout).
- **Entwicklungsmodus ohne Anmeldung:** nur wenn `OIDC_ISSUER_URL` leer ist, mit
  sichtbarem Hinweis „No sign-in“ wie in der Vorlage. Nicht für den
  Produktivbetrieb; ein gesetztes `OIDC_ISSUER_URL` schaltet ihn ab, ein
  Ausfall von Keycloak führt nie dorthin.

Ablauf:

1. Ein nicht angemeldeter Benutzer wird zur Anmeldung bei Keycloak geleitet.
   Der Go-Dienst ist ein serverseitiger OIDC-Client und verwendet
   Authorization Code Flow mit PKCE (`S256`).
2. Nach dem Callback prüft der Go-Dienst die OIDC-Antwort einschließlich
   Signatur, vertrauenswürdigem Issuer, Audience, Ablaufzeit, `state`,
   `nonce` und PKCE-Bindung. Nur nach erfolgreicher Authentifizierung und
   Prüfung der konfigurierten Keycloak-Rolle bzw. Gruppe erhält der Benutzer
   eine GUI-Sitzung. Unbekannte oder fehlende Berechtigungen verweigern Zugriff.
3. Der Go-Dienst prüft die gültige Sitzung und GUI-Berechtigung bei jedem
   geschützten Request, einschließlich direkter Detail-URLs und
   Datenabfragen. Ein Logout beendet mindestens die lokale Sitzung; erneuter
   Zugriff erfordert eine gültige Anmeldung. Ob zusätzlich ein Keycloak-weites
   Logout erfolgen soll, ist im Review zu entscheiden.
4. Für Gateway-Aufrufe fordert der Go-Dienst unabhängig von der
   Benutzeranmeldung ein eigenes Token bei `/oauth/access` mit
   `client_credentials` und `read` an. Es darf nur nach erfolgreicher
   GUI-Autorisierung für geschützte Inhalte eingesetzt werden.

Das Gateway validiert derzeit eigene opaque Tokens und erhält über dieses
Verfahren weder die Keycloak-Benutzeridentität noch deren Rollen. Das
GUI-Zugriffsrecht wird ausschließlich im Go-Dienst durchgesetzt; ein direkter
Gateway-Client unterliegt nur dessen eigener Authentifizierung und
Autorisierung. Individuelle Datenpunktrechte und benutzerbezogene
Gateway-Auditierung sind nicht Teil dieses Vorschlags. Falls sie später
benötigt werden, sind gesonderte Backend-Änderungen für die Akzeptanz
geeigneter Keycloak-Access-Tokens oder einen echten Token-Exchange samt
Vertrauens- und Rechtekonzept erforderlich.

### 5.2 Sicherheits- und Betriebsanforderungen

- Gateway-URL und Credentials sind ausschließlich serverseitige
  Betriebskonfiguration; dasselbe gilt für Keycloak-Client-Credentials.
  Keycloak- und Gateway-Tokens bleiben serverseitig. Secrets, Tokens und
  interne Gateway-Antwortdetails dürfen nicht in HTML, Browser-Speicher oder
  Logs erscheinen. Der kurzlebige OIDC-Authorization-Code im Callback ist
  protokollbedingt ausgenommen und darf nicht protokolliert werden.
- Die Sitzung verwendet ein zufälliges, ausschließlich serverseitig zugeordnetes
  Session-Cookie mit `Secure`, `HttpOnly` und angemessenem `SameSite`-Attribut;
  Session-ID nach erfolgreicher Anmeldung erneuern. Sitzungen haben absolute
  und Inaktivitäts-Ablaufzeiten. Serverseitige Token- und Sitzungsdaten sind
  vor unbefugtem Zugriff geschützt und werden beim Logout gelöscht.
- `state` schützt den Anmeldefluss gegen CSRF; zustandsändernde GUI-Aktionen
  einschließlich Logout benötigen einen geeigneten CSRF-Schutz. Redirect-URIs
  und Rücksprungziele sind strikt auf vertrauenswürdige Ziele beschränkt.
- Ablauf und Entzug von Benutzerzugriff dürfen nicht unbegrenzt durch eine
  lokale Sitzung überdauert werden: Sitzungsdauer und Erneuerung bzw.
  erneute Berechtigungsprüfung sind explizit zu konfigurieren. Bei nicht
  möglicher Prüfung nach Ablauf des zulässigen Prüfintervalls kein Zugriff.
- Direkter Zugriff auf den Go-Dienst darf keine Authentifizierung umgehen;
  vorgeschaltete Proxys sind optional für TLS-Terminierung und dürfen nicht
  ungeprüft Benutzeridentität oder Berechtigungen über Header vorgeben.
- TLS-Zertifikate der Gegenstellen werden geprüft. Entwicklungsausnahmen
  müssen explizit konfiguriert und dürfen nicht produktiver Standard sein.
  Credentials werden extern bereitgestellt und nicht ins Repository aufgenommen.
- Serverseitige Behandlung und Ausgabe von API-Daten müssen gegen
  HTML-/JavaScript-Injection schützen. Aus Gateway-Links werden keine
  unkontrollierten externen Requests; nur konfigurierte Gateway-Ursprünge
  dürfen angesprochen werden.
- Tokenablauf wird serverseitig behandelt; Client-Credentials erzeugen ein
  neues Token und keinen vorausgesetzten Refresh-Token. Begrenzte Timeouts
  und kontrollierte Wiederholungen verhindern blockierte Anfragen.
- Ein Konfigurationsfehler, nicht erreichbares Gateway oder fehlende
  Berechtigung führt zu einem sichtbaren Fehler, nicht zu einem leeren
  Erfolgszustand. Betriebslogs enthalten Diagnoseinformationen ohne
  Credentials, Tokens und unnötige Datenpunktwerte.

Keycloak-Realm und -Client, berechtigte Rollen bzw. Gruppen, Sitzungs- und
Prüfintervalle, optionaler Reverse Proxy, Geheimnisverwaltung und
Ressourcenbudgets sind im Review zu bestimmen; bis dahin ist die Anwendung
nicht für ungeschützte Veröffentlichung vorgesehen.

### 5.3 Bereitstellung

Die GUI wird als Docker-Container `ghcr.io/noschvie/semantic-knx-viewer`
bereitgestellt (Port `8091`). GitHub-Workflows nach Vorbild von
`phylax-syslog-service` erstellen Images für `linux/amd64` und `linux/arm64`
für `main`, `development`, Feature-Branches und Release-Tags. Betriebskonfiguration zusätzlich zu Gateway und Keycloak: `TZ`
(D6), Zwischenspeicherdauer der Kennzahlen (D11) und Schwellwert für
`last-event` (Abschnitt 3.3).

## 6. Qualitätsanforderungen und Abnahmekriterien

Die folgenden Kriterien definieren den vorgeschlagenen Abnahmeumfang; sie sind
noch keine Aussage über den Implementierungsstand.

| ID | Prüfkriterium |
|---|---|
| K1 | Eine Installation mit mindestens 101 Datenpunkten, darunter ein Mapping ohne aktuellen Zustand, zeigt sämtliche Einträge; eine Suche findet auch einen Treffer außerhalb der ersten API-Seite. Fehlende Seiten erzeugen einen Unvollständigkeitshinweis. |
| K2 | Liste und Detail verwenden dieselbe öffentliche Ressourcen-ID; direkte Detail-URL und Browser-Zurücknavigation funktionieren. Fehlende Werte werden nicht als `0`, „offline“ oder Fehler dargestellt. |
| K3 | Zahlen-, Binär-, Text-, Objekt- und Nullwerte werden wie in Abschnitt 3.3 behandelt; unparsebare Werte bleiben sichtbar. Ein DPT-Wechsel wird nicht unbemerkt als heutiger Typ interpretiert. |
| K4 | Über `history-events` (Abschnitt 4.2) liefern die vordefinierten und zulässigen freien Zeiträume bis zu einem Monat bei Ereignissen auch vor 24 Stunden und bei mehr als 100.000 Treffern korrekt navigierbare Ergebnisse. Ein leerer Zeitraum ist von einem unvollständigen Ergebnis unterscheidbar; zu lange Bereiche werden abgelehnt. |
| K5 | Zeitbereichsgrenzen und Anzeige sind bei Wechsel zwischen Sommer- und Winterzeit sowie für zwei unterschiedlich konfigurierte Container-Zeitzonen eindeutig; ungültige oder mehrdeutige lokale Eingaben werden nicht still akzeptiert. |
| K6 | Tokenablauf, 401, 403, 404, 429, 5xx, Timeout und Teilfehler erzeugen die vorgesehenen Zustände; nach Wiederherstellung ist eine erneute Abfrage möglich. |
| K7 | Die GUI-Texte sind englisch. Die Hauptabläufe sind bei 320 CSS-Pixeln Breite und auf Desktop nutzbar; Bedienelemente sind mit Tastatur erreichbar, Fokus sichtbar, Diagrammdaten tabellarisch zugänglich und Status nicht allein farbcodiert. Ziel ist WCAG 2.2 AA für die GUI. |
| K8 | Anmeldung über Keycloak gewährt nur Benutzern mit konfigurierter GUI-Berechtigung Zugriff; ohne gültige Sitzung, nach Logout und bei fehlender Rolle bleiben direkte URLs geschützt. Ungültige OIDC-Antworten werden abgewiesen, Ausfall oder Ablauf der erforderlichen Berechtigungsprüfung führt nicht zu anonymem Zugriff; ohne Anmeldung ist die GUI nur im Entwicklungsmodus erreichbar (leeres `OIDC_ISSUER_URL`, sichtbares „No sign-in“). Browser und Logs enthalten weder Client-Secrets noch Tokens. Gateway-Aufrufe erfolgen ausschließlich mit dem technischen `read`-Client. |
| K9 | Bei sichtbarer Seite wird im Standardintervall aktualisiert, im Hintergrund nicht fortlaufend; Wiederaufnahme und manuelle Aktualisierung zeigen den Zeitpunkt des letzten erfolgreichen Abrufs. |
| K10 | Die GUI unterstützt bis zu fünf gleichzeitige Benutzer; die Teiltextsuche benötigt keine neue Backend-Suchfunktion. Konkrete Last- und Antwortzeitziele sind noch festzulegen. |
| K11 | GitHub-Workflows erzeugen und veröffentlichen ausführbare Docker-Images für `linux/amd64` und `linux/arm64`. |
| K12 | Die Übersicht zeigt die vier Kacheln, Events pro Stunde (24 h), Events pro Tag (31 Tage) und die Top 5 Datenpunkte (24 h); beide Diagramme sind als Tabelle zugänglich. Tage vor dem ältesten Event erscheinen als „No data“, nicht als 0. Ein Top-5-Eintrag öffnet die Detailansicht des richtigen Datenpunkts. Ein Fehler einer Kennzahl lässt die übrigen Kacheln und Panels nutzbar und erzeugt keinen Wert 0. |
| K13 | Die Seite „Service“ zeigt jede Prüfung mit Status als Text. Getrennte KNX-Verbindung ergibt „Degraded“, nicht erreichbare Datenbank oder API „Down“, fehlende Health-Information „Unknown“; keiner dieser Fälle erscheint als „Healthy“. Gesamtstatus in Kachel und Statusleiste stimmen überein. |
| K14 | Mit `TZ=Europe/Vienna` beginnen die Tagesbalken um 00:00 Ortszeit, auch über eine Zeitumstellung hinweg; die Statusleiste zeigt Zeitzone und aktuellen UTC-Offset. Ein unbekannter `TZ`-Wert verhindert den Start mit verständlicher Meldung. |
| K15 | Bei fünf gleichzeitig angemeldeten Benutzern mit geöffneter Übersicht fragt der Go-Dienst jede Kennzahl höchstens einmal je Zwischenspeicherdauer beim Gateway ab. |

Performance-Ziele für typische und große ETS-Projekte, Ereignisraten und
konkret unterstützte Browser sind vor der Implementierungsplanung anhand
realer Betriebsdaten festzulegen.

## 7. Review-Ergebnisse und offene Entscheidungen

1. **Umfang und Bedienkonzept:** 30-Sekunden-Polling ist akzeptiert. Für
   Gestaltung und Interaktion gelten die GUI-Richtlinien von
   `phylax-syslog-viewer` als Vorlage; deren konkrete Inhalte und notwendige
   Abweichungen sind noch zu prüfen.
2. **Verlauf / A1:** Zeiträume bis zu einem Kalendermonat sind akzeptiert.
   Der API-Vertrag ist als Vendor-Erweiterung `history-events` umgesetzt
   ([#83](https://github.com/Noschvie/semantic-knx-gateway/issues/83), Abschnitt 4.2). Die genaue Berechnung der
   Monatsgrenze bei Monatsenden und Zeitumstellungen:
   Entschieden in Phase 6b: „7 Tage“ und „1 Monat“ zählen Kalendertage und
   -monate in der Container-Zeitzone vom Ende zurück (Ende 31.03. ergibt
   als frühesten Start den 28.02., bei kürzerem Monat auf dessen letzten Tag
   begrenzt; ein freier Zeitraum darf frühestens dort beginnen); „24 Stunden“
   sind absolut 24 Stunden. Eine nicht existierende oder mehrdeutige lokale
   Zeit wird abgelehnt. Der Viewer liest höchstens 1.000.000 Ereignisse je
   Zeitraum (Cache höchstens 8 Verläufe, insgesamt 2.000.000 Ereignisse); das
   Diagramm zeichnet ab 2.000 Ereignissen bis zu 500 Zeitscheiben, die Tabelle
   bleibt vollständig.
   Die Ereigniszahl ergibt sich nicht allein aus dem Zeitraum.
3. **Semantik / A2:** Es werden nur die vom bestehenden Backend ermöglichten
   Zuordnungen berücksichtigt.
4. **Zugang / D3:** Entschieden (2026-12-18): Realm nur per Konfiguration,
   Client `semantic-knx-viewer`, Rolle `knx-viewer`, Abmelden auch bei
   Keycloak, Entwicklungsmodus ohne Anmeldung nur bei leerem `OIDC_ISSUER_URL`
   (Abschnitt 5.1). Offen sind Betriebsverantwortung und Sitzungsdauern.
5. **Last / A3:** Bis zu fünf gleichzeitige Benutzer; Teiltextsuche ohne neue
   Backend-Unterstützung ist akzeptiert. Anlagengröße, Ereignisrate und
   konkrete Performance-Ziele bleiben offen.
6. **Zeit und Einheiten:** Entschieden (2026-12-18): Container-Zeitzone wie
   beim Syslog-Viewer, Anzeige in der Statusleiste (D6); ersetzt die zuvor
   akzeptierten Browser-Einstellungen. Übliche DPTs und Einheiten sollen
   unterstützt werden. Die genaue DPT-/Einheitenmatrix
   und der Umgang mit nicht eindeutig gelieferten Werten sind noch abzustimmen.
7. **Betriebsmodell:** Entschieden (2026-12-18): Image
   `ghcr.io/noschvie/semantic-knx-viewer`, Port `8091`, Workflows nach
   `phylax-syslog-service`; unterstützte Browser: aktuelle Chromium-, Firefox-
   und Safari/WebKit-Versionen. Zielumgebung und TLS-/Credential-Infrastruktur
   bleiben offen.
8. **Übersicht und Service / D10, A5:** Übersicht als Startseite und
   Service-Seite nach Vorbild des Syslog-Viewers sind entschieden; A5 ist im
   Gateway umgesetzt ([#98](https://github.com/Noschvie/semantic-knx-gateway/issues/98), Abschnitt 4.3).
   Zwischenspeicherdauern 60 s / 15 min und Schwellwert `last-event` 60 min
   sind als konfigurierbare Standardwerte entschieden. Das Gateway hat keine
   automatische Retention; Events werden nur per Purge bzw. beim knx-lens-Import
   mit `deleteExistingForDay` gelöscht. Vor der Abnahme ist auf dem produktiven
   Gateway zu prüfen, dass kein Purge kürzer als 31 Tage eingesetzt wird.

## 8. Grundlagen

- [Projektübersicht](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/Readme.md) und
  [Architektur und Ressourcenmodell](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/ARCHITECTURE.md).
- [KNX IoT OpenAPI](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/docs/knxiot_api_openapi.yaml) und
  [API-Beispiele](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/API-TESTING.md).
- [Aktuelles OAuth-Modell](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/docs/oauth/current-api-auth.md) und
  [Zeitstempelkonvention](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/docs/API_TIMESTAMP_CONVENTION.md).
- Implementierung: [API-Mount und Middleware](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/rest-api.js),
  [Datenpunkt-Routen](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/datapoints.js),
  [Transformation](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/helpers/knx-iot-transform.js),
  [Event-Store](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/storage/event-store.js) und
  [Paginierung](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/helpers/knx-iot-uuid.js).
- Health und Verlauf: [Health-Route](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/health.js),
  [history-events](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/helpers/history-events.js).
- Statistik: [Statistik-Routen](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/statistics.js),
  [Statistik-Store](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/storage/statistics-store.js),
  [Datenbank-Routen](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/database.js) und
  [Tunnel-Manager](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/knx/tunnel-manager.js).
- [Implementierungsplan](IMPLEMENTATION_PLAN.md) dieses Repositorys.
- Vorlage `phylax-syslog-viewer` im Repository `Noschvie/phylax-syslog-service`:
  `docs/design/viewer-design-v0.2.md` (Overview, §5.1) und
  `docs/requirements/responsive-web-gui-v0.6.md` (App-Shell, Statusleiste).
- [Analytics-Erweiterungen](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/docs/specifications/REST_API_ANALYTICS_EXTENSIONS.md) sind ein
  gesonderter Entwurf und keine Grundlage für zugesagte GUI-Funktionen.
