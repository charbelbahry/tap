// Owner: Role B. Rules: PLAN.md section 6, "Quests".

package game

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/charbelbahry/tap/internal/protocol"
	"github.com/charbelbahry/tap/internal/world"
)

// rewardStr formats a human-readable summary of quest rewards.
func (g *Game) rewardStr(r world.Reward) string {
	var parts []string
	if r.DamageBonus > 0 {
		parts = append(parts, fmt.Sprintf("+%d damage", r.DamageBonus))
	}
	if r.MaxHPBonus > 0 {
		parts = append(parts, fmt.Sprintf("+%d max HP", r.MaxHPBonus))
	}
	if r.Item != "" {
		name := r.Item
		if it, ok := g.world.Items[r.Item]; ok && it.Name != "" {
			name = it.Name
		}
		parts = append(parts, name)
	}
	if r.Title != "" {
		parts = append(parts, fmt.Sprintf("title %q", r.Title))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

// findStartingRoomForItem finds which room initially spawns itemID.
func (g *Game) findStartingRoomForItem(itemID string) string {
	for id, r := range g.world.Map.Rooms {
		if slices.Contains(r.Items, itemID) {
			return id
		}
	}
	return ""
}

// itemCarriedByAnyone reports whether any player is currently holding itemID.
func (g *Game) itemCarriedByAnyone(itemID string) bool {
	for _, p := range g.players {
		if slices.Contains(p.Inventory, itemID) {
			return true
		}
	}
	return false
}

// findGiverQuest selects the active or next available quest for p from giverID.
func (g *Game) findGiverQuest(p *Player, giverID string) (string, world.Quest) {
	var candidateIDs []string
	for id, q := range g.world.Quests {
		if q.Giver == giverID {
			candidateIDs = append(candidateIDs, id)
		}
	}
	sort.Strings(candidateIDs)

	for _, id := range candidateIDs {
		q := g.world.Quests[id]
		prog := p.Quests[id]
		if prog != nil && prog.Status == "completed" {
			continue
		}
		if q.Needs != "" {
			req := p.Quests[q.Needs]
			if req == nil || req.Status != "completed" {
				continue
			}
		}
		return id, q
	}
	return "", world.Quest{}
}

// advanceKillQuest updates active quests with kill objectives matching npcID.
func (g *Game) advanceKillQuest(p *Player, npcID string) {
	if p == nil || p.Quests == nil {
		return
	}
	for id, prog := range p.Quests {
		if prog.Status == "active" {
			q := g.world.Quests[id]
			if q.Objective.Kill == npcID {
				prog.Killed = true
				g.log.Info("quest_progress", "player", p.Name, "quest", id, "progress", "1/1")
			}
		}
	}
}

// quest handles QUEST <npc>: accepts, checks or completes the NPC's next quest.
// Replies: OK {"quest_id":..,"description":..,"reward":..,"status":".."},
// ERR 404 NPC_NOT_FOUND, ERR 406 NO_QUEST_AVAILABLE.
func (g *Game) quest(p *Player, args string) Result {
	if p == nil || strings.TrimSpace(args) == "" {
		return Result{Reply: protocol.ErrBadRequest}
	}
	npcID, _ := g.findNPCInRoom(p.Room, args)
	if npcID == "" {
		return Result{Reply: protocol.ErrNPCNotFound}
	}
	if p.Quests == nil {
		p.Quests = make(map[string]*QuestProgress)
	}
	qID, q := g.findGiverQuest(p, npcID)
	if qID == "" {
		return Result{Reply: protocol.ErrNoQuest}
	}

	prog := p.Quests[qID]
	switch {
	case prog == nil: // first call: accept the quest
		p.Quests[qID] = &QuestProgress{Status: "active"}
		g.log.Info("quest_accepted", "player", p.Name, "quest", qID, "giver", npcID)
		return g.questReply(qID, q, "available")
	case !objectiveMet(p, q, prog):
		return g.questReply(qID, q, "active")
	}
	g.completeQuest(p, q)
	prog.Status = "completed"
	g.log.Info("quest_completed", "player", p.Name, "quest", qID, "reward", g.rewardStr(q.Reward))
	return g.questReply(qID, q, "completed")
}

// questReply builds the OK reply for QUEST.
func (g *Game) questReply(qID string, q world.Quest, status string) Result {
	resp, _ := json.Marshal(map[string]any{
		"quest_id":    qID,
		"description": q.Description,
		"reward":      g.rewardStr(q.Reward),
		"status":      status,
	})
	return Result{Reply: "OK " + string(resp)}
}

// objectiveMet reports whether p has done what quest q asks.
func objectiveMet(p *Player, q world.Quest, prog *QuestProgress) bool {
	if q.Objective.Kill != "" {
		return prog.Killed
	}
	return q.Objective.Deliver != "" && slices.Contains(p.Inventory, q.Objective.Deliver)
}

// completeQuest takes the delivered item back to its spawn room and grants the rewards.
func (g *Game) completeQuest(p *Player, q world.Quest) {
	if item := q.Objective.Deliver; item != "" {
		p.Inventory = slices.DeleteFunc(p.Inventory, func(id string) bool { return id == item })
		if spawn := g.findStartingRoomForItem(item); spawn != "" {
			g.roomItems[spawn] = append(g.roomItems[spawn], item)
		}
	}

	p.DamageBonus += q.Reward.DamageBonus
	p.MaxHP += q.Reward.MaxHPBonus
	p.HP += q.Reward.MaxHPBonus
	if q.Reward.Title != "" {
		p.Title = q.Reward.Title
	}
	if q.Reward.Item != "" && !g.itemCarriedByAnyone(q.Reward.Item) {
		// Items are unique: if the reward was dropped in a room, it moves from there.
		for room, items := range g.roomItems {
			g.roomItems[room] = slices.DeleteFunc(items, func(id string) bool { return id == q.Reward.Item })
		}
		p.Inventory = append(p.Inventory, q.Reward.Item)
		if it, ok := g.world.Items[q.Reward.Item]; ok {
			p.DamageBonus += it.DamageBonus
			p.MaxHP += it.MaxHPBonus
		}
	}
}

// quests handles QUESTS. Reply: OK [{"quest_id":..,"status":..,"progress":..}].
func (g *Game) quests(p *Player) Result {
	if p == nil {
		return Result{Reply: protocol.ErrBadRequest}
	}
	if len(p.Quests) == 0 {
		return Result{Reply: "OK []"}
	}

	qIDs := make([]string, 0, len(p.Quests))
	for id := range p.Quests {
		qIDs = append(qIDs, id)
	}
	sort.Strings(qIDs)

	list := make([]map[string]any, 0, len(qIDs))
	for _, id := range qIDs {
		prog := p.Quests[id]
		entry := map[string]any{"quest_id": id, "status": prog.Status}
		if prog.Status == "active" {
			entry["progress"] = "0/1"
			if objectiveMet(p, g.world.Quests[id], prog) {
				entry["progress"] = "1/1"
			}
		}
		list = append(list, entry)
	}

	data, _ := json.Marshal(list)
	return Result{Reply: "OK " + string(data)}
}
