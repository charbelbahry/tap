// Owner: Role C.
// One WebSocket message = one protocol line. Lines starting with "EVT" are
// events; any other line answers the oldest command in `pending`.
// Server text is always shown with textContent, never innerHTML.
"use strict";

const $ = (id) => document.getElementById(id);
const pending = []; // [{cmd, quiet}]
let ws;
let me = "";
let chatScope = "GLOBAL";

// ---------- helpers ----------

// "item.pilgrims_candle" -> "Pilgrims Candle"
function label(id) {
  return String(id).split(".").pop().replace(/_/g, " ")
    .replace(/\b\w/g, (c) => c.toUpperCase());
}

function json(line) {
  try { return JSON.parse(line.slice(3)); } catch { return null; }
}

function addLine(listId, text) {
  const li = document.createElement("li");
  li.textContent = text;
  $(listId).appendChild(li);
  $(listId).scrollTop = $(listId).scrollHeight;
}

function btn(text, cmd) {
  const b = document.createElement("button");
  b.className = "btn";
  b.textContent = text;
  b.onclick = () => send(cmd);
  return b;
}

function img(src, fallback) {
  const i = document.createElement("img");
  i.src = src;
  i.onerror = () => { i.onerror = null; i.src = fallback; };
  return i;
}

// Fill a list with one <li> per id: icon, name, then action buttons.
function fillList(listId, ids, folder, actions) {
  const ul = $(listId);
  ul.replaceChildren();
  for (const id of ids) {
    const li = document.createElement("li");
    if (folder) li.append(img(`assets/${folder}/${id}.png`, `assets/${folder}/_default.png`));
    li.append(" " + label(id) + " ");
    for (const [text, cmd] of actions) li.append(btn(text, `${cmd} ${id}`));
    ul.appendChild(li);
  }
}

// quiet: no game-log line for the reply. raw=false: also keep it out of the raw log
// (used by the background LOOK poll so it does not bury real traffic).
function send(cmd, quiet = false, raw = true) {
  if (!ws || ws.readyState !== WebSocket.OPEN) return;
  pending.push({ cmd, quiet, raw });
  ws.send(cmd);
  if (raw) addLine("raw-log", "> " + cmd);
}

// "ERR 408 NOT_IN_COMBAT" -> "not in combat"
function errText(line) {
  return line.split(" ").slice(2).join(" ").toLowerCase().replace(/_/g, " ");
}

// ---------- replies ----------

function onReply(cmd, line, quiet) {
  const verb = cmd.split(" ")[0].toUpperCase();
  const ok = line.startsWith("OK");

  if (!ok) {
    if (verb === "CONNECT") $("login-error").textContent = line;
    else addLine("game-log", `✗ ${cmd}: ${errText(line)}`);
    return;
  }

  switch (verb) {
    case "CONNECT":
      me = cmd.split(" ")[1];
      $("login").hidden = true;
      $("game").hidden = false;
      ["LOOK", "STATUS", "INVENTORY", "QUESTS", "WHO"].forEach((c) => send(c, true));
      setInterval(() => send("LOOK", true, false), 5000);
      break;
    case "LOOK": {
      const d = json(line);
      showRoom(d);
      if (!quiet && d) {
        addLine("game-log", `You look around: ${d.room.name}. Exits: ${Object.keys(d.room.exits || {}).join(", ") || "none"}.`);
      }
      break;
    }
    case "STATUS": {
      const d = json(line);
      showStatus(d);
      if (!quiet && d) addLine("game-log", `Status: ${d.hp} / ${d.max_hp} HP, ${d.status}.`);
      break;
    }
    case "INVENTORY": {
      const ids = json(line) || [];
      fillList("inventory", ids, "items", [["Drop", "DROP"]]);
      if (!quiet) addLine("game-log", `Inventory: ${ids.map(label).join(", ") || "empty"}.`);
      break;
    }
    case "QUESTS": {
      const list = json(line) || [];
      $("quests").replaceChildren();
      for (const q of list) {
        addLine("quests", `${label(q.quest_id)} · ${q.status}${q.progress ? " " + q.progress : ""}`);
      }
      if (!quiet) addLine("game-log", `Quests: ${list.length ? list.map((q) => `${label(q.quest_id)} (${q.status})`).join(", ") : "none"}.`);
      break;
    }
    case "WHO": {
      // RFC form "OK players=3", or the subject's {"room":[...],"server":3}.
      const d = json(line);
      const n = d && d.server != null ? d.server : line.split("=")[1];
      $("count-online").textContent = n;
      if (!quiet) addLine("game-log", `Players online: ${n}.`);
      break;
    }
    case "TALK": {
      const npc = label(cmd.split(" ").slice(1).join(" "));
      // RFC form "OK <text>", or the subject's {"npc":..,"dialogue":..}.
      const d = json(line);
      const text = d && d.dialogue ? d.dialogue : line.slice(3);
      showStory(npc, text);
      addLine("game-log", `${npc}: "${text}"`);
      break;
    }
    case "QUEST": {
      const d = json(line);
      if (d) {
        showStory(label(d.quest_id), `${d.description} (${d.status}, reward: ${d.reward})`);
        addLine("game-log", `Quest ${label(d.quest_id)}: ${d.status}.`);
      } else addLine("game-log", line);
      send("QUESTS", true);
      send("STATUS", true);
      break;
    }
    case "MOVE": case "FLEE": case "TAKE": case "DROP": case "ATTACK": case "DEFEND":
      addLine("game-log", describe(cmd, line));
      REFRESH[verb].forEach((c) => send(c, true));
      break;
    case "GROUP":
      if (line.includes("group=")) $("group-status").textContent = line.slice(3);
      if (cmd.toUpperCase() === "GROUP LEAVE") $("group-status").textContent = "No group";
      $("group-invite").replaceChildren();
      break;
    case "QUIT":
      break; // the socket closes right after
    default:
      if (!quiet) addLine("game-log", line);
  }
}

// What each action can change, so we only re-ask for that
// (the server allows 10 commands per second).
const REFRESH = {
  MOVE: ["LOOK", "STATUS"], FLEE: ["LOOK", "STATUS"],
  TAKE: ["LOOK", "INVENTORY"], DROP: ["LOOK", "INVENTORY"],
  ATTACK: ["LOOK", "STATUS"], DEFEND: ["STATUS"],
};

// One readable game-log line for MOVE, FLEE, TAKE, DROP, ATTACK and DEFEND replies.
function describe(cmd, line) {
  const verb = cmd.split(" ")[0].toUpperCase();
  const target = label(cmd.split(" ").slice(1).join(" "));
  const d = json(line);
  const value = line.split("=")[1];
  if (verb === "MOVE" || verb === "FLEE") return `${verb === "FLEE" ? "You flee" : "You go"} to ${label(value)}.`;
  if (verb === "TAKE") return `You take the ${label(value)}.`;
  if (verb === "DROP") return `You drop the ${label(value)}.`;
  if (verb === "ATTACK" && d) {
    return `You hit ${target} for ${d.damage} (enemy HP ${d.target_hp}). Your HP: ${d.attacker_hp}. ${d.status.toUpperCase()}`;
  }
  if (verb === "DEFEND" && d) return `You raise your guard and take ${d.damage_taken} damage. Your HP: ${d.hp}. ${d.status.toUpperCase()}`;
  return `${cmd} → ${line.slice(3)}`;
}

// ---------- minimap ----------
// The client only sees the rooms the server shows it, so the map grows as you
// explore: visited rooms by name, exits you have seen but not entered as "?".
const STEP = { north: [0, -1], south: [0, 1], east: [1, 0], west: [-1, 0], up: [1, -1], down: [-1, 1] };
const map = { pos: {}, names: {}, links: new Set(), here: "" };

function updateMap(room) {
  if (!(room.id in map.pos)) map.pos[room.id] = [0, 0]; // the first room is the centre
  map.names[room.id] = room.name;
  map.here = room.id;
  const [x, y] = map.pos[room.id];
  for (const [dir, to] of Object.entries(room.exits || {})) {
    const step = STEP[dir.toLowerCase()];
    if (!step) continue;
    if (!(to in map.pos)) map.pos[to] = [x + step[0], y + step[1]];
    map.links.add([room.id, to].sort().join("|"));
  }
  drawMap();
}

function drawMap() {
  const W = 130, H = 46, BOX_W = 118, BOX_H = 28;
  const cells = Object.values(map.pos);
  const minX = Math.min(...cells.map((c) => c[0])), minY = Math.min(...cells.map((c) => c[1]));
  const cols = Math.max(...cells.map((c) => c[0])) - minX + 1;
  const rows = Math.max(...cells.map((c) => c[1])) - minY + 1;
  const canvas = $("map");
  canvas.width = cols * W;
  canvas.height = rows * H;
  const ctx = canvas.getContext("2d");
  const css = getComputedStyle(document.documentElement);
  const color = (v) => css.getPropertyValue(v).trim();
  const centre = (id) => [(map.pos[id][0] - minX + 0.5) * W, (map.pos[id][1] - minY + 0.5) * H];

  ctx.strokeStyle = color("--edge");
  ctx.lineWidth = 3;
  for (const link of map.links) {
    const [a, b] = link.split("|").map(centre);
    ctx.beginPath(); ctx.moveTo(...a); ctx.lineTo(...b); ctx.stroke();
  }

  ctx.font = "16px VT323, monospace";
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";
  for (const id of Object.keys(map.pos)) {
    const [cx, cy] = centre(id);
    const known = id in map.names;
    ctx.fillStyle = id === map.here ? color("--amber") : color("--panel");
    ctx.fillRect(cx - BOX_W / 2, cy - BOX_H / 2, BOX_W, BOX_H);
    ctx.lineWidth = 2;
    ctx.setLineDash(known ? [] : [4, 3]);
    ctx.strokeStyle = known ? color("--amber") : color("--dim");
    ctx.strokeRect(cx - BOX_W / 2, cy - BOX_H / 2, BOX_W, BOX_H);
    ctx.setLineDash([]);
    ctx.fillStyle = id === map.here ? color("--bg") : known ? color("--text") : color("--dim");
    ctx.fillText(known ? map.names[id] : "?", cx, cy, BOX_W - 6);
  }
}

function showRoom(d) {
  if (!d || !d.room) return;
  $("room-name").textContent = d.room.name || label(d.room.id);
  $("room-desc").textContent = d.room.description || "";
  const roomImg = $("room-img");
  roomImg.onerror = () => { roomImg.onerror = null; roomImg.src = "assets/rooms/_default.png"; };
  roomImg.src = `assets/rooms/${d.room.id}.png`;

  fillList("items", d.items || [], "items", [["Take", "TAKE"]]);
  fillList("npcs", d.npcs || [], "npcs", [["Talk", "TALK"], ["Attack", "ATTACK"], ["Quest", "QUEST"]]);
  $("players").replaceChildren();
  for (const p of d.players || []) addLine("players", p);
  $("count-room").textContent = (d.players || []).length;

  $("exits").replaceChildren();
  for (const dir of Object.keys(d.room.exits || {})) $("exits").append(btn(dir, "MOVE " + dir));
  updateMap(d.room);
}

function showStatus(d) {
  if (!d) return;
  const max = d.max_hp || 100;
  $("hp-fill").style.width = Math.max(0, Math.min(100, (d.hp / max) * 100)) + "%";
  $("hp-text").textContent = `${d.hp} / ${max}`;
  $("me").textContent = `${me} · ${d.status}`;
}

function showStory(title, text) {
  const h = document.createElement("h3");
  h.textContent = title;
  const p = document.createElement("p");
  p.textContent = text;
  $("story").replaceChildren(h, p);
}

// ---------- events ----------

function onEvent(line) {
  const w = line.split(" ");
  const [, scope, type] = w;

  if (type === "CHAT") {
    addLine("chat-log", `[${scope}] ${w[3]}: ${w.slice(4).join(" ")}`);
    const li = $("chat-log").lastChild;
    li.dataset.scope = scope;
    li.hidden = scope !== chatScope;
    // Unread marker on the tab of a scope you are not looking at.
    const tab = document.querySelector(`#chat-tabs [data-scope="${scope}"]`);
    if (li.hidden && tab && !tab.textContent.endsWith(" *")) tab.textContent += " *";
  } else if (scope === "STATS") {
    $("count-online").textContent = line.split("=")[1];
  } else if (scope === "GROUP" && type === "INVITE") {
    const leader = w[3];
    $("group-invite").replaceChildren(`Invite from ${leader} `, btn("Join", "GROUP JOIN " + leader));
  } else if (scope === "GROUP") {
    addLine("game-log", `${w[3]} ${type === "JOIN" ? "joined" : "left"} your group`);
  } else if (scope === "ROOM" && (w[3] === me || w[4] === me)) {
    // about us: our own reply already logged it and refreshed the room
  } else if (scope === "ROOM") {
    // PRESENCE, ITEM, COMBAT: log it and refresh the room
    addLine("game-log", roomEventText(w));
    send("LOOK", true);
  }
  // anything else is unknown: ignored (it is still in the raw log)
}

// "EVT ROOM PRESENCE ENTER bob" -> "bob enters the room."
function roomEventText(w) {
  const type = w[2];
  if (type === "PRESENCE") return `${w[4]} ${w[3] === "ENTER" ? "enters" : "leaves"} the room.`;
  if (type === "ITEM") return `${w[4]} ${w[3] === "TAKE" ? "takes" : "drops"} the ${label(w[5])}.`;
  if (type === "COMBAT") {
    const d = json("OK " + w.slice(5).join(" ")) || {};
    return `${w[3]} fights ${label(w[4])}: ${d.status || ""}${d.target_hp != null ? `, enemy HP ${d.target_hp}` : ""}.`;
  }
  return w.slice(2).join(" ");
}

// ---------- connection ----------

function connect() {
  const proto = location.protocol === "https:" ? "wss" : "ws";
  ws = new WebSocket(`${proto}://${location.host}/ws`);

  ws.onmessage = (e) => {
    const line = String(e.data).replace(/\r?\n$/, "");
    if (line.startsWith("EVT")) {
      addLine("raw-log", "< " + line);
      return onEvent(line);
    }
    const p = pending.shift();
    if (!p || p.raw) addLine("raw-log", "< " + line);
    if (!p) return; // greeting "OK hello proto=1"
    onReply(p.cmd, line, p.quiet);
  };

  ws.onclose = () => {
    $("game").hidden = true;
    $("login").hidden = true;
    $("closed").hidden = false;
  };
}

// ---------- UI wiring ----------

$("game").hidden = true;
$("login").hidden = false;

$("login-form").onsubmit = (e) => {
  e.preventDefault();
  $("login-error").textContent = "";
  send("CONNECT " + $("login-name").value.trim());
};

document.querySelectorAll("#commands button[data-cmd]").forEach((b) => {
  b.onclick = () => send(b.dataset.cmd);
});

// Opening the Inventory or Quests dropdown sends that command; only one stays open.
document.querySelectorAll("#commands details[data-cmd]").forEach((d) => {
  d.ontoggle = () => {
    if (!d.open) return;
    send(d.dataset.cmd);
    document.querySelectorAll("#commands details[open]").forEach((o) => { if (o !== d) o.open = false; });
  };
});

// Each chat tab shows only its own scope, and Send posts to that scope.
function showChatScope(scope) {
  chatScope = scope;
  document.querySelectorAll("#chat-tabs [data-scope]").forEach((b) => {
    const on = b.dataset.scope === scope;
    b.classList.toggle("active", on);
    if (on) b.textContent = b.textContent.replace(" *", "");
  });
  for (const li of $("chat-log").children) li.hidden = li.dataset.scope !== scope;
}
document.querySelectorAll("#chat-tabs [data-scope]").forEach((b) => {
  b.onclick = () => showChatScope(b.dataset.scope);
});

$("chat-form").onsubmit = (e) => {
  e.preventDefault();
  const msg = $("chat-input").value.trim();
  if (msg) send(`CHAT ${chatScope} ${msg}`);
  $("chat-input").value = "";
};

document.querySelectorAll("#log-tabs [data-log]").forEach((b) => {
  b.onclick = () => {
    $("game-log").hidden = b.dataset.log !== "game-log";
    $("raw-log").hidden = b.dataset.log !== "raw-log";
  };
});

$("raw-form").onsubmit = (e) => {
  e.preventDefault();
  const cmd = $("raw-input").value.trim();
  if (cmd) send(cmd);
  $("raw-input").value = "";
};

$("group-create").onclick = () => send("GROUP CREATE");
$("group-leave").onclick = () => send("GROUP LEAVE");
$("invite-form").onsubmit = (e) => {
  e.preventDefault();
  const name = $("invite-name").value.trim();
  if (name) send("GROUP INVITE " + name);
  $("invite-name").value = "";
};

$("reconnect").onclick = () => location.reload();

["chat-log", "game-log", "raw-log", "items", "npcs", "players", "inventory", "quests"]
  .forEach((id) => $(id).replaceChildren());

showChatScope("GLOBAL");
connect();
