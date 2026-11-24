*This project has been created as part of the 42 curriculum by adadra, cbahry, ddergham.*

# TAP: The Last Vigil

## Description

TAP (The Answer Protocol) is a small multiplayer text adventure, a MUD (Multi-User Dungeon). Players connect to one shared server, explore a dark fantasy world, chat, pick up items, fight enemies, form groups and complete quests in real time.

The project has four parts, all written in **Go**:

| Part | What it does |
|---|---|
| **Server** (`cmd/server`) | Holds the world and every player, implements every RFC 42TAP command and event, writes JSON logs |
| **CLI client** (`cmd/cli`) | Play from a terminal by typing raw RFC commands; events appear while you type |
| **GUI client** (`cmd/gui`) | A pixel-art web page served by a small Go program that bridges the browser (WebSocket) to the server (TCP) |
| **World data** (`data/world.yaml`) | 11 rooms, 9 NPCs, 8 items and 5 quests, validated when the server starts |

The story: King Aurenth rang a great bell to ask how his kingdom could never die. Something answered, and now nothing in Morvane can truly die. You are a Vigilant, woken by the last candle, and you must silence the bell.

## Instructions

**Requirements:** Go 1.24 or newer, `make`, and a web browser for the GUI. No C compiler, `npm` or internet connection is needed at run time (fonts and images are embedded in the GUI binary).

Quickest way to play, in three terminals:

```sh
make install          # once: downloads Go modules and golangci-lint
make run-server       # terminal 1: server on port 4242
make run-client       # terminal 2: CLI client
make run-client-gui   # terminal 3: then open http://127.0.0.1:8080
```

In the CLI, type `CONNECT yourname`, then `LOOK`, `MOVE east`, `CHAT GLOBAL hello` and so on. In the GUI, type a name and press Connect.

## Building and Running

| make | Plain Go command | Does |
|---|---|---|
| `make install` | `go mod download` and `go install .../golangci-lint@v2.15.0` | Downloads dependencies and the pinned linter |
| `make build` | `go build -o bin/ ./cmd/...` | Builds `bin/server`, `bin/cli` and `bin/gui` |
| `make run-server` | `go run ./cmd/server -port 4242 -world data/world.yaml` | Starts the game server |
| `make run-client` | `go run ./cmd/cli -addr 127.0.0.1:4242` | Starts the CLI client |
| `make run-client-gui` | `go run ./cmd/gui -port 8080 -server 127.0.0.1:4242` | Starts the GUI bridge; open `http://127.0.0.1:8080` |
| `make lint` | `golangci-lint run ./...` | Runs the linter (includes `go vet`, `staticcheck`, `errcheck`) |
| `make test` | `go test -race ./...` | Runs all tests with the race detector |
| `make fmt` | `gofmt -w .` | Formats the code |
| `make clean` | `rm -rf bin && go clean` | Removes build output |

Any variable can be overridden, for example `make run-server PORT=5000` or `make run-client-gui SERVER=10.0.0.5:4242 GUIPORT=9000` (useful when a port is busy or to play against another group's server).

**Program flags**

| Program | Flag | Default |
|---|---|---|
| server | `-port`, `-world` | `4242`, `data/world.yaml` |
| cli | `-addr` | `localhost:4242` |
| gui | `-port` (web page), `-server` (TAP server) | `8080`, `localhost:4242` |

**CLI choice.** The subject lets us choose between raw RFC commands and friendlier commands translated by the client. We chose **raw RFC commands**: the CLI sends exactly what you type and prints exactly what the server sends. It is about 50 lines, works with any group's server, and makes the protocol visible, which is useful for testing. It uses `chzyer/readline` so incoming events never break the line you are typing.

**GUI choice.** The GUI is web-based (the subject allows any toolkit, web included). `cmd/gui` is a Go program that serves one HTML/CSS/JS page (embedded in the binary with `go:embed`) and opens one TCP connection to the server for each browser tab. The JavaScript is only the display layer. We chose this because it needs no C compiler or OpenGL, and two tabs give two players, which makes testing easy.

## Architecture

```
Terminal: CLI client  ------------- TCP -------------+
                                                     v
Browser: page <-- WebSocket --> Go bridge -- TCP --> Game server --> JSON logs (stdout)
                                                     |
                                                     v
                                              data/world.yaml
```

- **Two layers.** `internal/server` deals only with sockets; `internal/game` deals only with rules and never touches the network. They meet through three methods: `Connect(name)`, `Handle(player, cmd, args)` and `Disconnect(player)`. Each returns the reply line plus a list of events (`{To: [names], Line: "EVT ..."}`), and the server sends the reply first, then the events. This kept the work split cleanly and lets the game be unit-tested without a network.
- **Inline handling, not a router framework.** Commands are dispatched through a plain Go map from command name to handler function (`handlers` in `internal/game/game.go`). The subject allows either; this is the simplest correct option.
- **Concurrency model.** One goroutine reads each client and one goroutine writes to it. All game state is protected by **one global mutex**, held while a command runs. Commands are tiny, so contention is not a problem, and one lock makes races impossible to get wrong. The game package itself needs no locking.
- **Slow or dead clients.** Each client has a buffered outgoing channel (256 lines). Sending never blocks: if a client's buffer is full, that client is disconnected. A broadcast therefore can never get stuck on one client, and a client dying mid-broadcast does not affect the others.
- **Clean disconnects.** When a read loop ends (QUIT, closed socket, error), cleanup runs exactly once: the player is removed from the game first, their items drop into the room, they leave their group, and only then are `GROUP LEAVE`, `ROOM PRESENCE LEAVE` and `STATS` events sent.
- **Framing.** `bufio.Scanner` with a 1024-byte limit splits the TCP stream into lines, so commands split across packets or merged into one packet both work. A trailing `\r` is removed, so CRLF clients work too.
- **World loading.** `internal/world` loads the YAML and validates every reference (exits, items and NPCs in rooms, start and safe rooms, quest givers, targets, prerequisites and rewards). The server refuses to start on any error.

## Protocol Implementation

We follow RFC 42TAP. Everything below is either a place where the RFC is unclear or an addition. Additions never change an RFC reply, and our clients ignore unknown events, so other groups' clients keep working.

**Where the RFC and the subject disagree**

| Topic | RFC | Subject example | Our server |
|---|---|---|---|
| `WHO` | `OK players=5` | `OK {"room":[...],"server":5}` | RFC form. Room players come from `LOOK`. |
| `TALK` | `OK Stay safe.` | `OK {"npc":"guard","dialogue":"..."}` | RFC form. |

The subject asks for strict RFC adherence, so the server uses the RFC forms. **Our GUI accepts both forms**, so it also works with servers that chose the subject's.

**Other unclear points**

| Problem | Decision |
|---|---|
| ABNF `1*VCHAR` forbids spaces and Unicode, but the prose requires both | We follow the prose |
| `CONNECT`'s ABNF ends in CRLF, everything else in LF | We send LF and accept both |
| Replies carry no request ID | Exactly one reply per command line, in order (blank lines get `ERR 400` too) |
| Non-obtainable item (`TAKE Sealed Altar`) | `ERR 404 ITEM_NOT_FOUND` (it is not available to take) |

**Extra error codes**

| Code | Message | When |
|---|---|---|
| 400 | `BAD_REQUEST` | Unknown command, missing argument, bad chat scope, invalid name, control characters, invalid UTF-8, or a line over 1024 bytes (this last case also closes the connection) |
| 402 | `ALREADY_CONNECTED` | A second `CONNECT` on one connection |
| 403 | `NOT_AUTHENTICATED` | Any command other than `CONNECT`/`QUIT` before `CONNECT` |
| 404 | `PLAYER_NOT_FOUND` | `GROUP INVITE` of an unknown player |
| 407 | `NOT_INVITED` | `GROUP JOIN` without an invite from that leader |
| 408 | `NOT_IN_COMBAT` | `DEFEND` or `FLEE` outside combat |
| 429 | `RATE_LIMITED` | More than 10 commands per second |

`ERR 900 CONNECTION_FAILED` (RFC) is sent when the server is full (100 connections), and by the GUI bridge when it cannot reach the server.

**Extra events** (the subject requires combat results to be broadcast and the GUI to show live item changes, but the RFC has no event for either)

```
EVT ROOM COMBAT <username> <npc-id> {"attacker_hp":80,"target_hp":15,"damage":10,"status":"combat"}
EVT ROOM ITEM TAKE <username> <item-id>
EVT ROOM ITEM DROP <username> <item-id>
```

**Extra commands:** `DEFEND` and `FLEE` (see Combat System).

**Who receives each event:** `PRESENCE` goes to the others in the room (not the mover); `ROOM CHAT` to everyone in the room, sender included; `GLOBAL CHAT` and `STATS` to everyone; `GROUP JOIN/LEAVE/CHAT` to group members; `GROUP INVITE <leader>` to the invited player only; `ROOM COMBAT` and `ROOM ITEM` to the players in the room.

**Limits:** 1024 bytes per line, names of 1-32 characters (Unicode allowed, no spaces or control characters), 100 connections, 10 commands per second per client.

## Combat System

Combat in TAP is strictly **turn-based**. Each command issued by a player represents one discrete combat turn with no real-time timers:

1. **Turn Order & Initiative**:
   - The player acts first (dealing attack damage or raising defenses).
   - If the enemy survives, it counterattacks the player within the same turn.
   - In shared fights, multiple players can strike the same enemy; the enemy retaliates against whichever player just attacked it.

2. **Formulas & Scaling**:
   - **Player Attack**: `8 + rand(0..4) + DamageBonus` (where `DamageBonus` stacks bonuses from carried items like `Verger's Hammer` and quest rewards).
   - **Enemy Counterattack**: Random damage in `[DamageMin, DamageMax]` defined by the NPC's stats in `data/world.yaml`.

3. **Defensive Actions & Retreat**:
   - **`DEFEND`**: Sets a defensive stance; incoming enemy damage on that turn is halved (`dmg / 2`).
   - **`FLEE`**: Attempts to escape through a random room exit. Player has a 50% chance of taking an unmitigated hit before escaping.
   - **`MOVE <dir>` in Combat**: Permitted to ensure clients without a dedicated `FLEE` button never get stuck. The enemy deals a guaranteed free counterattack hit before the player moves.

4. **Death & Respawn**:
   - **Player Death**: When HP drops to $\le 0$, the player immediately respawns in the safe room (`loc.votive_chapel`) with **50 HP**, retaining all carried items. Combat state is cleared.
   - **Safe Room Healing**: Entering the safe room (`loc.votive_chapel`) through normal movement restores HP to full `MaxHP`.
   - **Enemy Respawn**: Dead enemies remain down for **45 seconds**, evaluated lazily whenever the room is inspected or entered (`LOOK`, `MOVE`, `ATTACK`), requiring zero background goroutines or timers.

5. **Boss Mechanics**:
   - **Bell Warden**: Heavy boss guarding the Bell Tower (150 HP, 10–16 damage). Best challenged with quest damage bonuses or in a party.
   - **Baal**: Secret boss in the Hall of the Answer (300 HP, 15–25 damage). Baal is immune to damage unless a player in the room is carrying **The Unspoken Question** (`item.unspoken_question`). Attacks without the item deal 0 damage.

6. **Results**: every attack and defend result is returned to the attacker, broadcast to the room as `EVT ROOM COMBAT <player> <npc-id> <json>`, and logged (`combat`, `enemy_killed`, `player_died`, `combat_flee`). When an enemy dies, everyone who was fighting it leaves combat.

**Why this design**

- **One command = one turn, no timers.** The RFC is request/response, so each `ATTACK` naturally becomes one full exchange (player hits, enemy answers). There are no background goroutines or clocks to keep in sync, which keeps the server simple and the behaviour easy to test and explain.
- **Player acts first.** The player chose to act, so they get initiative; when an enemy dies from that hit it cannot answer, which rewards finishing blows.
- **Small random range (`8-12`).** Fights feel a bit uncertain without being unfair, and the numbers are easy to reason about (the Rotting Sentry takes about 3 hits).
- **`DEFEND` and `FLEE`.** They give a real choice each turn: take less damage, or get out. `MOVE` is also allowed in combat (with a free enemy hit) so a player using another group's client, which may have no `FLEE` button, can never be stuck.
- **Respawn with 50 HP, keeping items.** Death costs something (half health, back to the start) without destroying progress, and it matches the story: the candle pulls you back.
- **Bosses reward cooperation.** The Bell Warden is hard alone but fair for two players or a prepared player, and Baal needs the quest item, which ties combat to the quest chain.

## Quest System

The quest engine is driven through `QUEST <npc>` and `QUESTS`:

1. **State Machine (`QUEST <npc>`)**:
   - **Acceptance**: First call accepts the next available quest from the NPC and replies `status: available`.
   - **Active**: Subsequent calls before fulfilling objectives reply `status: active`.
   - **Completion**: Once objectives are satisfied, claims rewards and replies `status: completed`.
   - **Exhaustion**: If no more quests are available from this NPC, replies `ERR 406 NO_QUEST_AVAILABLE`.

2. **Objective Types**:
   - **Kill Quests**: Target enemy NPC must be slain.
   - **Delivery Quests**: Carried item must be present in player inventory. On delivery, the item is removed from the player and automatically returned to its original world spawn room so other players can complete the quest.

3. **Prerequisites & Party Credit**:
   - **Chained Quests (`needs`)**: Quests with prerequisite requirements stay hidden until the required quest is completed.
   - **Shared Group Credit**: Slaying an enemy awards kill credit to the attacker and all group members present in the same room (`g.groupMembersInRoom`).

4. **Quest Listing (`QUESTS`)**:
   - Returns a JSON array of all active and completed quests for the player, including objective completion progress (`0/1` or `1/1`).

5. **Rewards**: damage bonus, max HP bonus, a title, and/or a unique item. Reward items stay unique: if another player already carries the item, the quest still completes but the item must be handed over with `DROP`/`TAKE`; if it lies in a room, it moves to the player.

6. **Logging**: `quest_accepted`, `quest_progress` (kill credited) and `quest_completed` (with the reward) are logged.

**Why this design**

- **One command does everything.** `QUEST <npc>` accepts, checks and completes, so no extra commands are needed and every other group's client can play our quests with only the RFC commands.
- **Completion is checked when you return to the giver**, not automatically: talking to the NPC again is the natural moment to claim a reward, and it keeps all quest logic in one function.
- **Progress is per player**, so several players can do the same quest; delivered items go back to where they spawned so the next player can find them.
- **Chains (`needs`)** turn five small quests into a story (sentry → bell → scroll → Baal) without any extra code.
- **Everything is data.** Quests, objectives and rewards live in `world.yaml`, so adding or tuning a quest needs no code change.

## World Design

The world of **Morvane** is a dark, interconnected ruin set around King Aurenth's hubris and the primeval entity Baal:

### Map Topology (11 Rooms)

```
                                      [Bell Tower]
                                           |
[Sunken Stair] --- [Ossuary] ------- [Throne Ruin] ------- [Burned Library]
      | (down)         |                                          |
[Hall of the       [Crypt Gate]                            [Hanged Garden]
  Answer]              |                                          |
                   [Votive Chapel] -- [Pilgrim's Road] ---- [Silent Market]
                     (safe room)
```

- **Outer Circuit Loop**: `Votive Chapel` $\rightarrow$ `Pilgrim's Road` $\rightarrow$ `Silent Market` $\rightarrow$ `Hanged Garden` $\rightarrow$ `Burned Library` $\rightarrow$ `Throne Ruin` $\rightarrow$ `Ossuary` $\rightarrow$ `Crypt Gate` $\rightarrow$ `Votive Chapel`.
- **Branch 1 (North)**: `Throne Ruin` $\rightarrow$ `Bell Tower` (Bell Warden boss).
- **Branch 2 (West/Down)**: `Ossuary` $\rightarrow$ `Sunken Stair` $\rightarrow$ `Hall of the Answer` (Baal secret boss).

### NPCs (9 Entities)

| NPC ID | Name | Role | Location | Description |
|---|---|---|---|---|
| `npc.sister_ilvane` | Sister Ilvane | `quest_giver` | Votive Chapel | Gentle keeper of the last candle. Gives Quests 1 & 3. |
| `npc.old_corvin` | Old Corvin | `quest_giver` | Crypt Gate | Tired gravedigger. Gives Quest 2. |
| `npc.mute_merchant` | Mute Merchant | `dialogue` | Silent Market | Has not spoken in 90 years; communicates via gestures. |
| `npc.zaza` | Zaza | `quest_giver` | Silent Market | King's former herald who read the question. Gives Quests 4 & 5. |
| `npc.rotting_sentry` | Rotting Sentry | `enemy` | Pilgrim's Road | Undead guard (30 HP, 4–8 dmg). |
| `npc.grave_hound` | Grave Hound | `enemy` | Ossuary | Skeletal hound (40 HP, 6–10 dmg). |
| `npc.fallen_knight` | Fallen Knight | `enemy` | Throne Ruin | Guardian of the empty throne (80 HP, 8–12 dmg). |
| `npc.bell_warden` | Bell Warden | `enemy` | Bell Tower | Boss of the tower (150 HP, 10–16 dmg). |
| `npc.baal` | Baal | `enemy` | Hall of the Answer | Primeval entity (300 HP, 15–25 dmg). |

### Items (8 Artifacts)

| Item ID | Name | Obtainable | Location | Effect / Purpose |
|---|---|---|---|---|
| `item.pilgrims_candle` | Pilgrim's Candle | `true` | Votive Chapel | Flavor item. |
| `item.rusted_censer` | Rusted Censer | `true` | Silent Market | Flavor item. |
| `item.funeral_bread` | Funeral Bread | `true` | Hanged Garden | Flavor item. |
| `item.burial_shroud` | Burial Shroud | `true` | Burned Library | Delivery item for Quest 2. |
| `item.heralds_scroll` | Herald's Scroll | `true` | Sunken Stair | Delivery item for Quest 4. |
| `item.sealed_altar` | Sealed Altar | `false` | Throne Ruin | World fixture (`obtainable: false`). |
| `item.vergers_hammer` | Verger's Hammer | `true` | Quest 2 Reward | $+6$ Attack Damage while carried. |
| `item.unspoken_question` | The Unspoken Question | `true` | Quest 4 Reward | Nullifies Baal's damage immunity. |

## Server Logging

The server logs with Go's standard `log/slog` package, using its **JSON handler**, to **standard output**. Every line is one JSON object with a precise timestamp (`time`, RFC 3339 with nanoseconds), a level (`level`) and an event name (`msg`). `slog` writes each line in one call, so logging adds no noticeable cost.

| `msg` | Level | Fields | When |
|---|---|---|---|
| `listening` | INFO | `addr` | Server started |
| `connect` / `disconnect` | INFO | `ip`, `player` | Every TCP connection and disconnection (QUIT or abrupt) |
| `command` | INFO | `ip`, `player`, `cmd`, `args` | Every line received |
| `reply` | INFO (OK) / WARN (ERR) | `ip`, `player`, `line` | Every reply, so every error code is visible |
| `event` | INFO | `line`, `recipients` | Every broadcast event |
| `item_taken` / `item_dropped` | INFO | `player`, `item`, `room` (`reason: disconnect` when a leaving player's items drop) | Item movements |
| `npc_talk` | INFO | `player`, `npc`, `room` | NPC interactions |
| `combat` | INFO | `player`, `npc`, `result` (JSON) | Every attack and defend result |
| `enemy_killed`, `player_died`, `combat_flee` | INFO | `player`, `npc`, rooms | Combat outcomes |
| `quest_accepted`, `quest_progress`, `quest_completed` | INFO | `player`, `quest`, `reward` | Quest progress |
| `flood` | WARN | `ip`, `player` | More than 10 commands in one second (abuse) |
| `rapid_connections` | WARN | `ip` | More than 10 connections in one minute from one IP (abuse) |
| `server_full`, `line_too_long` | WARN | `ip` | Connection limit reached, oversized line |
| `world_invalid`, `server_stopped` | ERROR | `err` | Bad world file, or the port is unavailable |

**Monitoring examples** (with `jq`):

```sh
make run-server | tee server.log                       # watch live and keep a copy
jq -c 'select(.level != "INFO")' server.log            # only warnings and errors
jq -c 'select(.msg == "flood" or .msg == "rapid_connections")' server.log   # abuse
jq -c 'select(.player == "alice")' server.log          # one player's whole session
jq -c 'select(.msg | startswith("quest"))' server.log  # quest progress
```

## Testing

**Automated tests:** `make test` runs every test with the race detector. They cover the protocol (framing, split and merged packets, CRLF, Unicode, control characters, line limits, rate limiting), every command and error code, presence and chat recipients, groups and leadership, disconnects during broadcasts, slow clients, items (uniqueness, IDs and display names, multi-word names), combat, quests, world validation, and the GUI bridge.

**Multiplayer by hand:**

1. `make run-server`, then two CLIs (`make run-client`) and the GUI in two browser tabs (each tab is one player).
2. Connect as `alice` and `bob`. `WHO` and the GUI's "Online" counter show the count; it updates when someone joins or quits.
3. `MOVE north` with one player: the others see `EVT ROOM PRESENCE LEAVE`, and players in the new room see `ENTER`.
4. Try `CHAT GLOBAL`, `CHAT ROOM` (only that room) and, after `GROUP CREATE` / `GROUP INVITE bob` / `GROUP JOIN alice`, `CHAT GROUP`.
5. Items: in the Votive Chapel, `TAKE Pilgrim's Candle` with one player, then `TAKE item.pilgrims_candle` with the other (`ERR 404 ITEM_NOT_FOUND`), then `DROP pilgrims_candle` and take it with the other.
6. Robustness: kill a client with Ctrl+C or close a tab; the others see `LEAVE` and `STATS`, and the server keeps running. Try `printf 'WHO\nLOOK\n' | nc localhost 4242` for merged commands.

**Combat:** `STATUS` shows 100 HP. `ATTACK Sister Ilvane` gives `ERR 405 NPC_NOT_HOSTILE`. Go east to Pilgrim's Road and `ATTACK Rotting Sentry` until `"status":"victory"`; try `DEFEND` and `FLEE` during a fight. To test death, go to the Hall of the Answer (north, north, west, down) and `ATTACK baal`: he takes no damage without the Unspoken Question, so you die and respawn in the Votive Chapel with 50 HP.

**Quests:** `QUEST Sister Ilvane` (kill quest, `available`), kill the Rotting Sentry, `QUEST Sister Ilvane` again (`completed`), then `QUESTS`. For the delivery quest, take the Burial Shroud from the Burned Library and `QUEST Old Corvin` twice; you receive the Verger's Hammer. `QUEST Mute Merchant` gives `ERR 406 NO_QUEST_AVAILABLE`.

## Group Contributions

| Member | Role | Responsibilities |
|---|---|---|
| **cbahry** | A: network and social | TCP server (`internal/server`): connections, read/write goroutines, framing, disconnect cleanup, abuse detection, logging; `CONNECT`, `QUIT`, `CHAT`, `WHO`, `GROUP`; CLI client; WebSocket-TCP bridge; server tests; README Architecture and Server Logging |
| **adadra** | B: world and gameplay | World loader and validator (`internal/world`), `data/world.yaml`; `LOOK`, `MOVE`, `TAKE`, `DROP`, `INVENTORY`, `TALK`, `ATTACK`, `DEFEND`, `FLEE`, `STATUS`, `QUEST`, `QUESTS`; balance; game tests; README Combat System, Quest System and World Design |
| **ddergham** | C: GUI and compliance | Web GUI (`internal/gui/web`: layout, pixel styling, protocol handling, all buttons, minimap, art); Makefile; compliance checklist; README Description, Instructions, Building and Running, Protocol Implementation and Testing |

All three agreed the protocol decisions and the server/game contract together on day one, and reviewed each other's pull requests.

## Resources

- RFC 42TAP, "The Answer Protocol" — the protocol we implement (attached to the subject)
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) (requirement keywords) and [RFC 5234](https://www.rfc-editor.org/rfc/rfc5234) (ABNF)
- [Go documentation](https://go.dev/doc/): `net`, `bufio`, `log/slog`, `encoding/json`, `embed`, `testing`; [Effective Go](https://go.dev/doc/effective_go)
- [gorilla/websocket](https://github.com/gorilla/websocket), [chzyer/readline](https://github.com/chzyer/readline), [yaml.v3](https://pkg.go.dev/gopkg.in/yaml.v3), [golangci-lint](https://golangci-lint.run/)
- [MDN: WebSocket API](https://developer.mozilla.org/en-US/docs/Web/API/WebSocket) and [Canvas API](https://developer.mozilla.org/en-US/docs/Web/API/Canvas_API)
- [MUD (Wikipedia)](https://en.wikipedia.org/wiki/Multi-user_dungeon) — background on multi-user dungeons
- Fonts: Jacquard 12 and VT323 (SIL Open Font License, see `internal/gui/web/assets/fonts/OFL.txt`)

**How AI was used**

- **Planning:** to turn the subject and RFC into a project plan, a compliance checklist and a list of RFC ambiguities, which we then discussed and decided on together.
- **Code review and testing:** to review our code for bugs and RFC deviations, suggest edge-case tests (split packets, slow clients, item races), and check our work against the evaluation sheet.
- **Art:** the room and character pixel art in `internal/gui/web/assets/` was AI-generated.
- **Documentation:** to help draft and proofread parts of this README.

Every piece of code was read, tested and understood by its owner, and each member walked the others through their part before the evaluation.
