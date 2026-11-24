// Owner: Role B. Rules: PLAN.md section 6, "Combat".

package game

import (
	"encoding/json"
	"math/rand"
	"sort"
	"strings"
	"time"

	"github.com/charbelbahry/tap/internal/protocol"
)

// isNPCAlive reports whether the NPC is currently alive and revives it if 45s elapsed.
func (g *Game) isNPCAlive(id string) bool {
	npc, ok := g.world.NPCs[id]
	if !ok {
		return false
	}
	if npc.Role != "enemy" {
		return true
	}
	respawn, dead := g.enemyRespawnAt[id]
	if !dead {
		return true
	}
	if time.Now().After(respawn) {
		delete(g.enemyRespawnAt, id)
		g.enemyHP[id] = npc.Stats.HP
		return true
	}
	return false
}

// calcDamage calculates random damage in [min, max] plus bonus.
func calcDamage(min, max, bonus int) int {
	dmg := min
	if max > min {
		dmg += rand.Intn(max - min + 1)
	}
	return dmg + bonus
}

// roomHasItem reports whether any player in roomID carries itemID.
func (g *Game) roomHasItem(roomID, itemID string) bool {
	for _, p := range g.players {
		if p.Room == roomID {
			for _, carried := range p.Inventory {
				if carried == itemID {
					return true
				}
			}
		}
	}
	return false
}

// handlePlayerDeath moves player to safe room with 50 HP and clears combat.
func (g *Game) handlePlayerDeath(p *Player) {
	g.log.Info("player_died", "player", p.Name, "room", p.Room, "killer", p.CombatTarget, "respawn", g.world.Map.SafeRoom)
	p.HP = 50
	p.Room = g.world.Map.SafeRoom
	p.InCombat = false
	p.CombatTarget = ""
}

// combatFreeHit applies one enemy counterattack to p.
func (g *Game) combatFreeHit(p *Player) {
	if p.CombatTarget == "" {
		return
	}
	npc := g.world.NPCs[p.CombatTarget]
	p.HP -= calcDamage(npc.Stats.DamageMin, npc.Stats.DamageMax, 0)
}

// creditKill awards kill credit to p and all group members in the same room.
func (g *Game) creditKill(p *Player, npcID string) {
	for _, m := range g.groupMembersInRoom(p) {
		g.recordQuestKill(m, npcID)
	}
}

// recordQuestKill is hooked into quest progression for kill objectives.
func (g *Game) recordQuestKill(p *Player, npcID string) {
	g.advanceKillQuest(p, npcID)
}

// combatReply marshals fields as the OK reply, logs the combat result, and sends
// the same JSON to the given players as EVT ROOM COMBAT <player> <npc> <json>.
func (g *Game) combatReply(fields map[string]any, to []string, player, npcID string) (string, Event) {
	resp, _ := json.Marshal(fields)
	g.log.Info("combat", "player", player, "npc", npcID, "result", string(resp))
	evt := Event{To: to, Line: "EVT ROOM COMBAT " + player + " " + npcID + " " + string(resp)}
	return "OK " + string(resp), evt
}

// attack handles ATTACK <npc>.
// Replies: OK {"attacker_hp":..,"target_hp":..,"damage":..,"status":".."},
// ERR 404 NPC_NOT_FOUND, ERR 405 NPC_NOT_HOSTILE. Event: ROOM COMBAT.
func (g *Game) attack(p *Player, args string) Result {
	if p == nil || strings.TrimSpace(args) == "" {
		return Result{Reply: protocol.ErrBadRequest}
	}

	npcID, npc := g.findNPCInRoom(p.Room, args)
	if npcID == "" || !g.isNPCAlive(npcID) {
		return Result{Reply: protocol.ErrNPCNotFound}
	}
	if npc.Role != "enemy" {
		return Result{Reply: protocol.ErrNPCNotHostile}
	}

	if g.enemyHP[npcID] == 0 {
		g.enemyHP[npcID] = npc.Stats.HP
	}

	playerDmg := g.playerDamage(p, npcID)
	g.enemyHP[npcID] -= playerDmg
	if g.enemyHP[npcID] <= 0 {
		return g.killEnemy(p, npcID, playerDmg)
	}

	p.InCombat = true
	p.CombatTarget = npcID
	p.HP -= calcDamage(npc.Stats.DamageMin, npc.Stats.DamageMax, 0)

	if p.HP <= 0 {
		oldRoom := p.Room
		g.handlePlayerDeath(p)
		reply, evt := g.combatReply(map[string]any{
			"attacker_hp": p.HP, "target_hp": g.enemyHP[npcID], "damage": playerDmg, "status": "defeat",
		}, g.namesInRoom(oldRoom), p.Name, npcID)
		return Result{Reply: reply, Events: append([]Event{evt}, g.presenceEvents(oldRoom, p)...)}
	}

	reply, evt := g.combatReply(map[string]any{
		"attacker_hp": p.HP, "target_hp": g.enemyHP[npcID], "damage": playerDmg, "status": "combat",
	}, g.othersInRoom(p), p.Name, npcID)
	return Result{Reply: reply, Events: []Event{evt}}
}

// playerDamage rolls p's hit: 8-12 plus bonuses. Baal takes no damage
// unless someone in the room carries the Unspoken Question.
func (g *Game) playerDamage(p *Player, npcID string) int {
	if npcID == "npc.baal" && !g.roomHasItem(p.Room, "item.unspoken_question") {
		return 0
	}
	return 8 + rand.Intn(5) + p.DamageBonus
}

// killEnemy ends a fight that p won: the enemy respawns in 45s and p's group gets kill credit.
func (g *Game) killEnemy(p *Player, npcID string, playerDmg int) Result {
	g.enemyHP[npcID] = 0
	g.enemyRespawnAt[npcID] = time.Now().Add(45 * time.Second)
	// Everyone fighting this enemy (shared fight) leaves combat, not just the killer.
	for _, other := range g.players {
		if other.CombatTarget == npcID {
			other.InCombat = false
			other.CombatTarget = ""
		}
	}
	p.InCombat = false
	p.CombatTarget = ""
	g.log.Info("enemy_killed", "player", p.Name, "npc", npcID, "room", p.Room)
	g.creditKill(p, npcID)

	reply, evt := g.combatReply(map[string]any{
		"attacker_hp": p.HP, "target_hp": 0, "damage": playerDmg, "status": "victory",
	}, g.namesInRoom(p.Room), p.Name, npcID)
	return Result{Reply: reply, Events: []Event{evt}}
}

// defend handles DEFEND. Replies: OK {"hp":..,"damage_taken":..,"status":".."},
// ERR 408 NOT_IN_COMBAT.
func (g *Game) defend(p *Player) Result {
	if p == nil || !p.InCombat || p.CombatTarget == "" {
		return Result{Reply: protocol.ErrNotInCombat}
	}

	target := p.CombatTarget // handlePlayerDeath clears it, the event still needs it
	npc := g.world.NPCs[target]
	taken := calcDamage(npc.Stats.DamageMin, npc.Stats.DamageMax, 0) / 2
	p.HP -= taken

	if p.HP <= 0 {
		oldRoom := p.Room
		g.handlePlayerDeath(p)
		reply, evt := g.combatReply(map[string]any{
			"hp": p.HP, "damage_taken": taken, "status": "defeat",
		}, g.namesInRoom(oldRoom), p.Name, target)
		return Result{Reply: reply, Events: append([]Event{evt}, g.presenceEvents(oldRoom, p)...)}
	}

	reply, evt := g.combatReply(map[string]any{
		"hp": p.HP, "damage_taken": taken, "status": "combat",
	}, g.othersInRoom(p), p.Name, target)
	return Result{Reply: reply, Events: []Event{evt}}
}

// flee handles FLEE. Replies: OK room=<room-id>, ERR 408 NOT_IN_COMBAT.
func (g *Game) flee(p *Player) Result {
	if p == nil || !p.InCombat {
		return Result{Reply: protocol.ErrNotInCombat}
	}

	r := g.world.Map.Rooms[p.Room]
	var exits []string
	for _, target := range r.Exits {
		exits = append(exits, target)
	}
	sort.Strings(exits)

	targetRoom := p.Room
	if len(exits) > 0 {
		targetRoom = exits[rand.Intn(len(exits))]
	}

	// 50% chance of free hit before fleeing
	if rand.Intn(2) == 1 {
		g.combatFreeHit(p)
		if p.HP <= 0 {
			oldRoom := p.Room
			g.handlePlayerDeath(p)
			return Result{Reply: "OK room=" + p.Room, Events: g.presenceEvents(oldRoom, p)}
		}
	}

	oldRoom := p.Room
	g.log.Info("combat_flee", "player", p.Name, "npc", p.CombatTarget, "from", oldRoom, "to", targetRoom)
	p.Room = targetRoom
	p.InCombat = false
	p.CombatTarget = ""

	if targetRoom == g.world.Map.SafeRoom {
		p.HP = p.MaxHP
	}

	return Result{Reply: "OK room=" + targetRoom, Events: g.presenceEvents(oldRoom, p)}
}

// status handles STATUS. Reply: OK {"hp":..,"max_hp":..,"status":"healthy|wounded|combat"}.
func (g *Game) status(p *Player) Result {
	if p == nil {
		return Result{Reply: protocol.ErrBadRequest}
	}
	st := "healthy"
	if p.InCombat {
		st = "combat"
	} else if p.HP*100 < p.MaxHP*60 {
		st = "wounded"
	}

	resp, _ := json.Marshal(map[string]any{
		"hp":     p.HP,
		"max_hp": p.MaxHP,
		"status": st,
	})
	return Result{Reply: "OK " + string(resp)}
}
