"use strict";
// OpenLog Server admin page: presents the server's state (GET /api/state)
// and follows its events on /ws.

const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
let state = null;

async function api(method, path, body) {
  const r = await fetch(path, { method, headers: body ? { "Content-Type": "application/json" } : {}, body: body ? JSON.stringify(body) : undefined });
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(data.error || r.statusText);
  return data;
}

function showError(e) { $("error").textContent = e ? e.message || String(e) : ""; }

async function refresh() {
  try {
    state = await api("GET", "/api/state");
    render();
  } catch (e) { showError(e); }
}

function render() {
  const s = state.status, c = state.config;
  $("version").textContent = state.version;
  $("runState").textContent = s.running ? `serving on ${s.listen}` : "stopped";
  $("runState").className = "badge" + (s.running ? " on" : "");
  $("startStop").textContent = s.running ? "Stop server" : "Start server";
  $("summary").textContent = s.contest ? `${s.contest} — ${s.call} — ${s.qsos} QSOs, ${Math.round(s.score)} points — ${s.stations} stations` : "";
  $("logInfo").textContent = s.log ? s.log : "No log open: open or create one, then start the server.";
  if (document.activeElement?.closest("#netForm") == null) {
    $("cfgName").value = c.name; $("cfgListen").value = c.listen;
    $("cfgPassword").value = ""; $("cfgPassword").placeholder = c.has_password ? "unchanged" : "none";
    $("cfgNoPassword").checked = false;
    $("cfgDiscovery").checked = c.discovery; $("cfgAutoStart").checked = c.auto_start;
    $("cfgSpotAge").value = c.spot_age_min;
    $("cfgLiveScore").checked = c.livescore.enabled; $("cfgBackup").checked = c.auto_backup.enabled;
    $("cfgCheckUpdates").checked = c.check_updates;
  }
  if (state.update) showUpdate(state.update);
  renderStations(state.stations);
  renderPairs();
  renderClusters();
  renderSpotModes();
  renderChat(state.chat);
  clusterOut = (state.cluster_lines || []).map((l) => `${l.node}: ${l.text}`).slice(-clusterKeep);
  $("clusterOut").textContent = clusterOut.join("\n");
  $("clusterOut").scrollTop = 1e9;
  $("nodeList").innerHTML = (state.nodes || []).map((n) => `<option value="${esc(n)}">`).join("");
}

// showUpdate tells about an update check's answer under the header: a
// newer release with a download link, or (after Check for updates) that
// this is the latest or that the check failed.
function showUpdate(u) {
  const note = $("updateNote");
  if (u.newer) {
    note.innerHTML = `OpenLog ${esc(u.latest)} is available (this is ${esc(u.current)}). ` +
      `<a href="${esc(u.url)}" target="_blank" rel="noopener">Download…</a>`;
  } else if (u.error) {
    note.textContent = "Could not check for updates: " + u.error;
  } else {
    note.textContent = `OpenLog ${u.current} is the latest version.`;
  }
  note.hidden = false;
}

async function checkUpdates() {
  $("checkUpdates").disabled = true;
  try { showUpdate(await api("GET", "/api/update")); } catch (e) { showUpdate({ error: e.message }); }
  $("checkUpdates").disabled = false;
}

// setHTML changes an element's content if it is different, so that a
// refresh (whenever a station tunes) does not replace the buttons and
// choices the operator is using.
function setHTML(id, html) {
  const el = $(id);
  if (el.shownHTML === html) return false;
  el.shownHTML = html;
  el.innerHTML = html;
  return true;
}

function renderStations(list) {
  setHTML("stations", "<tr><th>Station</th><th>Op</th><th>Band</th><th>Mode</th><th>kHz</th><th></th><th>QSOs</th><th>Address</th></tr>" +
    (list || []).map((s) => `<tr class="${s.online ? "" : "off"}"><td>${esc(s.id)}</td><td>${esc(s.op)}</td><td>${esc(s.band)}</td><td>${esc(s.mode)}</td>` +
      `<td>${(s.freq_hz / 1000).toFixed(1)}</td><td>${s.online ? (s.run ? "RUN" : "S&amp;P") + (s.tx ? " TX" : "") : "off"}</td><td>${s.qsos}</td><td>${esc(s.addr)}</td></tr>` +
      // A station working two radios (SO2R, SO2V) gets a row for the second.
      (s.online && (s.band2 || s.freq_hz2) ? `<tr class="radio2"><td>&nbsp;&nbsp;radio 2</td><td></td><td>${esc(s.band2)}</td><td>${esc(s.mode2)}</td>` +
        `<td>${((s.freq_hz2 || 0) / 1000).toFixed(1)}</td><td>${(s.run2 ? "RUN" : "S&amp;P") + (s.tx2 ? " TX" : "")}</td><td></td><td></td></tr>` : "")).join(""));
}

// renderPairs lists the stations that follow another's radio.
function renderPairs() {
  const from = state.config.radio_from || {};
  setHTML("pairs", Object.keys(from).sort().map((id) => `<tr><td>${esc(id)} follows ${esc(from[id])}</td>` +
    `<td><button data-unpair="${esc(id)}">Remove</button></td></tr>`).join(""));
  setHTML("stationList", (state.stations || []).map((s) => s.id).sort().map((id) => `<option value="${esc(id)}">`).join(""));
}

function renderClusters() {
  const cfgs = state.config.clusters || [], sts = state.clusters || [];
  setHTML("clusters", "<tr><th>Node</th><th>Login</th><th>State</th><th>Spots</th><th></th></tr>" +
    cfgs.map((c, i) => {
      const st = sts[i] || { state: "off" };
      return `<tr><td>${esc(c.node)}</td><td>${esc(c.login_call) || "log call"}</td><td class="${esc(st.state)}">${esc(st.state)}${st.error ? " — " + esc(st.error) : ""}</td>` +
        `<td>${st.spots || 0}</td><td><button data-toggle="${i}">${c.enabled ? "Disable" : "Enable"}</button> <button data-remove="${i}">Remove</button></td></tr>`;
    }).join(""));
  const picked = $("cmdNode").value;
  if (setHTML("cmdNode", '<option value="">first connected</option>' + cfgs.map((c) => `<option>${esc(c.node)}</option>`).join("")) &&
    cfgs.some((c) => c.node === picked)) $("cmdNode").value = picked;
}

// renderSpotModes fills the Clusters settings menu: a check box per
// mode group, ticked when its spots are passed on.
function renderSpotModes() {
  const hide = state.config.hide_spot_modes || [], modes = state.spot_modes || [];
  const pass = modes.filter((m) => !hide.includes(m.id));
  $("spotModesText").textContent = "⚙ Spots: " + (!hide.length ? "all modes" : pass.length ? pass.map((m) => m.label.split(" ")[0]).join(", ") : "none");
  $("spotModes").innerHTML = modes.map((m) => `<label class="check"><input type="checkbox" data-mode="${esc(m.id)}"${hide.includes(m.id) ? "" : " checked"}>${esc(m.label)}</label>`).join("");
  $("spotModesAll").disabled = !hide.length;
}

function renderChat(list) {
  const text = (list || []).map((m) => `${m.time.slice(11, 16)} ${m.from}${m.to ? "→" + m.to : ""}: ${m.text}`).join("\n");
  if (text === $("chat").textContent) return; // leave it where it is scrolled
  $("chat").textContent = text;
  $("chat").scrollTop = 1e9;
}

async function saveConfig(change) {
  const c = structuredClone(state.config);
  change(c);
  try { await api("PUT", "/api/config", c); showError(null); } catch (e) { showError(e); }
  refresh();
}

// pairRadio makes a station follow another's radio ("" ends it).
async function pairRadio(station, from) {
  let ok = true;
  try { await api("POST", "/api/pair", { station, from }); showError(null); } catch (e) { ok = false; showError(e); }
  refresh();
  return ok;
}

function setup() {
  $("startStop").onclick = async () => {
    try { await api("POST", state.status.running ? "/api/stop" : "/api/start"); showError(null); } catch (e) { showError(e); }
    refresh();
  };
  $("openForm").onsubmit = async (e) => {
    e.preventDefault();
    try { await api("POST", "/api/log/open", { path: $("openPath").value.trim() }); showError(null); } catch (x) { showError(x); }
    refresh();
  };
  // The same contest picker as the logger's log chooser: the search
  // filters the list, arrow keys move in it, and a click or Enter opens
  // the station dialog.
  $("contestSearch").oninput = filterContests;
  $("contestSearch").onkeydown = (ev) => {
    const n = shownContests.length;
    if (ev.key === "ArrowDown") { ev.preventDefault(); contestPick = Math.min(contestPick + 1, n - 1); markContestPick(); }
    if (ev.key === "ArrowUp") { ev.preventDefault(); contestPick = Math.max(contestPick - 1, 0); markContestPick(); }
    if (ev.key === "Enter" && n) { ev.preventDefault(); startNewLog(shownContests[contestPick].id); }
  };
  $("newCancel").onclick = () => $("newDlg").close();
  $("newPath").oninput = () => { $("newPath").dataset.chosen = $("newPath").value ? "1" : ""; };
  $("newForm").onsubmit = async (e) => {
    e.preventDefault();
    const f = { contest: newContest, call: $("newCall").value, operators: $("newOps").value, grid: $("newGrid").value,
      exchange: $("newExch").value, category: $("newCat").value, power: $("newPower").value, assisted: $("newAssisted").value,
      band: $("newBand").value, path: $("newPath").value.trim() };
    try {
      await api("POST", "/api/log/new", f);
      $("newStatus").textContent = "";
      for (const id of ["newCall", "newOps", "newGrid", "newExch", "newPath"]) $(id).value = "";
      $("newPath").dataset.chosen = "";
      $("newDlg").close();
    } catch (x) { $("newStatus").textContent = x.message; }
    refresh();
  };
  $("checkUpdates").onclick = checkUpdates;
  $("netForm").onsubmit = (e) => {
    e.preventDefault();
    saveConfig((c) => {
      c.name = $("cfgName").value; c.listen = $("cfgListen").value || ":9888";
      c.discovery = $("cfgDiscovery").checked; c.auto_start = $("cfgAutoStart").checked;
      c.spot_age_min = +$("cfgSpotAge").value || 60;
      c.livescore.enabled = $("cfgLiveScore").checked; c.auto_backup.enabled = $("cfgBackup").checked;
      c.check_updates = $("cfgCheckUpdates").checked;
      if ($("cfgNoPassword").checked) c.new_password = "";
      else if ($("cfgPassword").value) c.new_password = $("cfgPassword").value;
      document.activeElement?.blur();
    });
  };
  $("addPair").onsubmit = async (e) => {
    e.preventDefault();
    if (!$("pairStation").value.trim() || !$("pairFrom").value.trim()) return;
    if (await pairRadio($("pairStation").value, $("pairFrom").value)) $("pairStation").value = $("pairFrom").value = "";
  };
  $("pairs").onclick = (e) => { if (e.target.dataset.unpair) pairRadio(e.target.dataset.unpair, ""); };
  $("addCluster").onsubmit = (e) => {
    e.preventDefault();
    const node = $("clusterNode").value.trim();
    if (!node) return;
    saveConfig((c) => { c.clusters = [...(c.clusters || []), { node, login_call: $("clusterLogin").value.trim().toUpperCase(), enabled: true }]; });
    $("clusterNode").value = ""; $("clusterLogin").value = "";
  };
  $("spotModes").onchange = () => {
    const hide = [...$("spotModes").querySelectorAll("input[data-mode]")].filter((i) => !i.checked).map((i) => i.dataset.mode);
    saveConfig((c) => { c.hide_spot_modes = hide; });
  };
  $("spotModesAll").onclick = () => saveConfig((c) => { c.hide_spot_modes = []; });
  document.addEventListener("click", (e) => { if (!$("spotMenu").contains(e.target)) $("spotMenu").open = false; });
  $("clusters").onclick = (e) => {
    const t = e.target.dataset;
    if (t.toggle != null) saveConfig((c) => { c.clusters[+t.toggle].enabled = !c.clusters[+t.toggle].enabled; });
    if (t.remove != null) saveConfig((c) => { c.clusters.splice(+t.remove, 1); });
  };
  $("clusterCmd").onsubmit = async (e) => {
    e.preventDefault();
    try { await api("POST", "/api/cluster/cmd", { node: $("cmdNode").value, line: $("cmdLine").value }); $("cmdLine").value = ""; showError(null); } catch (x) { showError(x); }
  };
  $("chatForm").onsubmit = async (e) => {
    e.preventDefault();
    try { await api("POST", "/api/chat", { to: $("chatTo").value.trim(), text: $("chatText").value }); $("chatText").value = ""; showError(null); } catch (x) { showError(x); }
  };
}

// The cluster output shown: the last clusterKeep lines, drawn at most
// every 200 ms, since a skimmer feed (RBN) sends many lines a second.
const clusterKeep = 300;
let clusterOut = [], clusterTimer = null;
function addClusterLine(line) {
  clusterOut.push(line);
  if (clusterOut.length > clusterKeep) clusterOut.shift();
  clusterTimer ??= setTimeout(() => {
    clusterTimer = null;
    const out = $("clusterOut");
    const atEnd = out.scrollTop + out.clientHeight >= out.scrollHeight - 4;
    out.textContent = clusterOut.join("\n");
    if (atEnd) out.scrollTop = 1e9;
  }, 200);
}

let pending = null;
function later() { if (!pending) pending = setTimeout(() => { pending = null; refresh(); }, 250); }

function connect() {
  const ws = new WebSocket(`ws://${location.host}/ws`);
  ws.onmessage = (m) => {
    const ev = JSON.parse(m.data);
    if (ev.type === "cluster_line" && state) {
      addClusterLine(`${ev.data.node}: ${ev.data.text}`);
      return;
    }
    if (ev.type === "warning") showError(new Error(ev.data));
    later();
  };
  ws.onclose = () => setTimeout(connect, 2000);
}

let contests = [], shownContests = [], contestPick = 0, newContest = "";

// filterContests lists the contests matching every word of the search.
function filterContests() {
  const words = $("contestSearch").value.trim().toLowerCase().split(/\s+/).filter(Boolean);
  shownContests = contests.filter((c) => words.every((w) => (c.id + " " + c.name).toLowerCase().includes(w)));
  contestPick = 0;
  const ul = $("contestList");
  ul.innerHTML = "";
  for (const c of shownContests) {
    const li = document.createElement("li");
    li.innerHTML = `<button>${esc(c.name)} <span class="muted">— ${esc(c.id)}</span></button>`;
    li.firstChild.onclick = () => startNewLog(c.id);
    ul.appendChild(li);
  }
  markContestPick();
}

function markContestPick() {
  [...$("contestList").children].forEach((li, i) => li.classList.toggle("active", i === contestPick));
}

// startNewLog opens the station dialog for a new master log of the
// contest: no contest category for a general log, a proposed file.
async function startNewLog(id) {
  const c = contests.find((x) => x.id === id);
  if (!c) return;
  newContest = id;
  $("newTitle").textContent = "New log: " + c.name;
  for (const el of document.querySelectorAll("#newForm .contest-only")) el.hidden = !!c.general;
  $("newPath").value = ""; $("newPath").dataset.chosen = "";
  $("newStatus").textContent = "";
  $("newDlg").showModal();
  $("newCall").focus();
  const r = await api("GET", "/api/default-path?contest=" + encodeURIComponent(id)).catch(() => null);
  if (r && !$("newPath").dataset.chosen && newContest === id) $("newPath").value = r.path;
}

(async function boot() {
  setup();
  contests = await api("GET", "/api/contests").catch(() => []);
  filterContests();
  await refresh();
  connect();
})();
