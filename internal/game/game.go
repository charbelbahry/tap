// Package game holds all game rules. It never touches the network.
//
// It is not safe for concurrent use: the server calls it under one lock,
// so nothing in this package needs a mutex.
//
// Owner: shared (written together on Day 1). Each other file in this
// package has one owner, named at its top.
package game

import (
	"log/slog"
	"time"

	"github.com/charbelbahry/tap/internal/protocol"
	"github.com/charbelbahry/tap/internal/world"
)

// Event is one line to push to a set of players.
type Event struct {
	To   []string // player names
	Line string   // full line, such as "EVT ROOM CHAT alice hello"
}

// Result is what a command produces. The server sends Reply first, then Events.
type Result struct {
	Reply  string
	Events []Event
	Close  bool // true after QUIT
}

// Player is one connected player.
type Player struct {
	Name   string
	Room   string
	Group  *Group // Role A
	Invite *Group // Role A: last group this player was invited to

	// Role B
	HP           int
	MaxHP        int
	DamageBonus  int
	Inventory    []string
	InCombat     bool
	CombatTarget string
	Title        string
	Quests       map[string]*QuestProgress
}

// QuestProgress tracks a player's state on one quest.
type QuestProgress struct {
	Status string
	Killed bool
}

// Group members are kept in join order. Members[0] is the leader.
type Group struct {
	ID      string
	Members []string
}

// Game is the whole world state.
type Game struct {
	world     *world.World
	log       *slog.Logger
	players   map[string]*Player
	nextGroup int

	// Role B
	roomItems      map[string][]string
	dialogueIdx    map[string]int
	enemyHP        map[string]int
	enemyRespawnAt map[string]time.Time
}

// New creates a game from loaded world data.
func New(w *world.World, log *slog.Logger) *Game {
	g := &Game{
		world:          w,
		log:            log,
		players:        map[string]*Player{},
		roomItems:      make(map[string][]string),
		dialogueIdx:    make(map[string]int),
		enemyHP:        make(map[string]int),
		enemyRespawnAt: make(map[string]time.Time),
	}
	if w != nil {
		for id, r := range w.Map.Rooms {
			items := make([]string, len(r.Items))
			copy(items, r.Items)
			g.roomItems[id] = items
		}
		for id, n := range w.NPCs {
			if n.Role == "enemy" {
				g.enemyHP[id] = n.Stats.HP
			}
		}
	}
	return g
}

// handlers maps each command to its handler. Commands that take no
// arguments ignore args. CONNECT is not here: see Connect.
var handlers = map[string]func(g *Game, p *Player, args string) Result{
	// Role A
	"QUIT":  func(*Game, *Player, string) Result { return Result{Reply: protocol.OKBye, Close: true} },
	"CHAT":  (*Game).chat,
	"WHO":   func(g *Game, _ *Player, _ string) Result { return g.who() },
	"GROUP": (*Game).group,

	// Role B
	"LOOK":      func(g *Game, p *Player, _ string) Result { return g.look(p) },
	"MOVE":      (*Game).move,
	"TAKE":      (*Game).take,
	"DROP":      (*Game).drop,
	"INVENTORY": func(g *Game, p *Player, _ string) Result { return g.inventory(p) },
	"TALK":      (*Game).talk,
	"ATTACK":    (*Game).attack,
	"DEFEND":    func(g *Game, p *Player, _ string) Result { return g.defend(p) },
	"FLEE":      func(g *Game, p *Player, _ string) Result { return g.flee(p) },
	"STATUS":    func(g *Game, p *Player, _ string) Result { return g.status(p) },
	"QUEST":     (*Game).quest,
	"QUESTS":    func(g *Game, p *Player, _ string) Result { return g.quests(p) },
}

// Handle runs one command for a connected player.
// CONNECT is handled separately by Connect, before a player exists.
func (g *Game) Handle(name, cmd, args string) Result {
	h, ok := handlers[cmd]
	if !ok {
		return Result{Reply: protocol.ErrBadRequest}
	}
	return h(g, g.players[name], args)
}

// allNames returns every connected player's name.
func (g *Game) allNames() []string {
	names := make([]string, 0, len(g.players))
	for name := range g.players {
		names = append(names, name)
	}
	return names
}

// namesInRoom returns the names of everyone in a room.
func (g *Game) namesInRoom(room string) []string {
	var names []string
	for _, p := range g.players {
		if p.Room == room {
			names = append(names, p.Name)
		}
	}
	return names
}

// othersInRoom returns everyone in p's room except p.
func (g *Game) othersInRoom(p *Player) []string {
	var names []string
	for _, other := range g.players {
		if other.Room == p.Room && other != p {
			names = append(names, other.Name)
		}
	}
	return names
}
