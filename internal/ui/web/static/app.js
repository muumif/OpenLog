// OpenLog browser user interface. All
// state lives in the Go session; this file renders panels, the log chooser
// and settings, and maps contest keyboard shortcuts onto the JSON API.
"use strict";

const $ = (id) => document.getElementById(id);
const esc = (v) => String(v ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
const api = async (method, path, body) => {
  const res = await fetch(path, {
    method, headers: { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw Object.assign(new Error(data.error || res.statusText), { data });
  return data;
};

// sent: the serial number a message gave the other station; the QSO is logged with it.
// exchSent: the call and exchange went out for this QSO (ESM's first Enter).
const state = { fields: [], contest: {}, running: true, radio: null, checkTimer: 0, bmBand: "", exchSent: false, sent: null, selected: 0, qsos: [] };

// app is /api/app: whether a log is open, recent logs, data folder.
const app = { open: false, recent: [] };

const setTitle = (t) => { document.title = t; };
const basename = (p) => p.split(/[\\/]/).pop();
const dirname = (p) => p.slice(0, p.length - basename(p).length - 1);

// ---------- entry line ----------

function entry() {
  const e = {
    call: $("call").value.trim().toUpperCase(),
    rst: $("rst").value.trim(),
    rst_rcvd: $("rstRcvd").value.trim(),
    mode: $("mode").value,
    freq: parseFloat($("freq").value) || (state.radio ? state.radio.state.FreqA / 1000 : 0),
  };
  if (state.sent) e.sent = state.sent;
  for (const f of state.fields) {
    const v = $("f_" + f.name).value.trim();
    e[f.name.toLowerCase()] = f.note ? v : v.toUpperCase(); // a note keeps its case
  }
  return e;
}

function wipe() {
  $("call").value = ""; $("rst").value = ""; $("rstRcvd").value = "";
  state.exchSent = false; state.sent = null;
  for (const f of state.fields) $("f_" + f.name).value = "";
  $("info").textContent = ""; $("status").textContent = "";
  ["partials", "nplus", "inlog"].forEach((id) => ($(id).textContent = ""));
  $("entryForm").classList.remove("dupe");
  rateCall("");
  worldMapFollow(entry());
  $("call").focus();
}

function setStatus(msg) { $("status").textContent = msg || ""; }

async function check() {
  const e = entry();
  worldMapFollow(e);
  rateCall(e.call.length < 2 ? "" : e.call);
  if (e.call.length < 2) return $("entryForm").classList.remove("dupe");
  const r = await api("POST", "/api/check", e);
  $("entryForm").classList.toggle("dupe", !!r.dupe); // the whole entry line goes red
  const parts = [];
  if (r.dupe) parts.push('<span class="dupe">DUPE</span>');
  if (r.new_mults && r.new_mults.length) parts.push('<span class="mult">NEW MULT ' + esc(r.new_mults.join(" ")) + "</span>");
  if (r.invalid) parts.push('<span class="dupe">' + esc(r.invalid) + "</span>");
  if (r.country) parts.push(`${esc(r.country)} (${esc(r.dxcc)}) ${esc(r.continent)} CQ${esc(r.cq_zone)} ITU${esc(r.itu_zone)} · ${Math.round(r.bearing)}° · ${Math.round(r.distance_km)} km`);
  if (state.contest.general && r.worked && r.last) {
    const times = r.worked > 1 ? r.worked + "×" : "once";
    parts.push(`<span class="worked">WORKED BEFORE ${times}, last ${r.last.time.slice(0, 16).replace("T", " ")} ${esc(r.last.band)} ${esc(r.last.mode)}</span>`);
  }
  if (r.worked_on && r.worked_on.length) parts.push("worked: " + esc(r.worked_on.join(", ")));
  if (r.warning) parts.push('<span class="dupe">' + esc(r.warning) + "</span>");
  $("info").innerHTML = parts.join(" · ");
  for (const [id, list] of [["partials", r.partials], ["nplus", r.n_plus_one], ["inlog", r.in_log]]) renderCalls(id, list, r.call_status);
  // prefill empty exchange fields
  for (const [k, v] of Object.entries(r.prefill || {})) {
    const inp = $("f_" + k);
    if (inp && !inp.value) inp.value = v;
  }
}

// rateCall shows how many sources know the entry call (check partials
// list, QRZ.com / HamQTH) as the entry line's border: known green, partly
// yellow, unknown red. Saved lookup answers rate it at once; the service
// is asked once the call has stayed unchanged a while.
const ratingClasses = ["known", "partly", "unknown"];
let rateTimer = 0;
function rateCall(call) {
  clearTimeout(rateTimer);
  $("entryForm").classList.remove(...ratingClasses);
  if (!call) return;
  const show = (r) => {
    if (!r.rating || $("call").value.trim().toUpperCase() !== call.trim().toUpperCase()) return;
    $("entryForm").classList.remove(...ratingClasses);
    $("entryForm").classList.add(r.rating);
  };
  api("POST", "/api/rate-call", { call, cached: true }).then(show, () => {});
  rateTimer = setTimeout(() => api("POST", "/api/rate-call", { call }).then(show, () => {}), 500);
}

// lookupCall shows QRZ.com / HamQTH data for a call in the status line;
// the service's name links to the call's page there. The saved answer
// first, then the service's.
async function lookupCall(call) {
  const show = (r, note) => {
    setStatus(`${r.call}: ${r.name} ${r.qth} ${r.grid} (`);
    let source = document.createTextNode(r.source);
    if (r.page) {
      source = document.createElement("a");
      source.href = r.page;
      source.target = "_blank";
      source.rel = "noopener";
      source.className = "quiet";
      source.textContent = r.source;
    }
    $("status").append(source, ")" + (note || ""));
  };
  const saved = await api("POST", "/api/lookup", { call, cached: true }).catch(() => null);
  if (saved) show(saved, ` (saved ${saved.saved.slice(0, 10)}, checking…)`);
  return api("POST", "/api/lookup", { call }).then((r) => show(r), (x) => setStatus(x.message));
}

// callClass maps app.CallStatus to the check window colours.
const callClass = ["", "needed", "dupe"];

function renderCalls(id, list, status) {
  const el = $(id);
  el.innerHTML = "";
  for (const c of list || []) {
    const s = document.createElement("span");
    s.textContent = c;
    s.className = callClass[(status || {})[c] || 0];
    s.onclick = () => { $("call").value = c; check(); $("call").focus(); };
    s.oncontextmenu = (e) => openMenu(e, callMenu(c));
    el.appendChild(s);
  }
}

async function logQSO() {
  try {
    const q = await api("POST", "/api/log", entry());
    wipe();
    if (q.warning) setStatus("Logged, but against the band change rule: " + q.warning);
    return q;
  } catch (err) { setStatus(err.message); return null; }
}

// Band change rule (YOTA: 10 minutes on a band for run stations), as the
// desktop status bar shows it: the time left on the band, red while the
// radio is on another band before then, and the changes this hour when
// they are limited. The server says where the station stands; the page
// counts down to "until".
async function refreshBandChange() {
  const freq = parseFloat($("freq").value) || 0;
  try { state.bandChange = await api("GET", "/api/bandchange?freq=" + freq); } catch { state.bandChange = null; }
  showBandChange();
}

// refreshContestClock asks for the contest clock; showContestClock counts
// it down every second in between.
async function refreshContestClock() {
  try { state.contestClock = await api("GET", "/api/clock"); } catch { state.contestClock = null; }
  showContestClock();
}

// clockHMS is a duration in ms as hours:minutes:seconds; clockHM in ns
// (Go's time.Duration) as hours:minutes.
const clockHMS = (ms) => { const s = Math.max(0, Math.ceil(ms / 1000)); return `${Math.floor(s / 3600)}:${String(Math.floor(s / 60) % 60).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}`; };
const clockHM = (ns) => { const m = Math.floor(ns / 6e10); return `${Math.floor(m / 60)}:${String(m % 60).padStart(2, "0")}`; };

// showContestClock mirrors the desktop: "Starts in", "Ends in" or
// "Contest over", with the operating time where the rules limit it.
function showContestClock() {
  const c = state.contestClock, el = $("contestclock");
  el.hidden = !c || !c.applies;
  if (el.hidden) return;
  const now = Date.now(), start = Date.parse(c.start), end = Date.parse(c.end);
  let text, danger = false;
  if (now < start) {
    el.textContent = "Starts in " + clockHMS(start - now);
    el.className = "bandchange";
    return;
  }
  text = now >= end ? "Contest over" : "Ends in " + clockHMS(end - now);
  if (c.max_operating) {
    text += ` · operated ${clockHM(c.operated)} of ${clockHM(c.max_operating)}`;
    danger = c.operated >= c.max_operating && now < end;
  }
  el.textContent = text;
  el.className = "bandchange" + (danger ? " danger" : "");
}

function showBandChange() {
  const b = state.bandChange, el = $("bandchange");
  el.hidden = !b || !b.applies;
  if (el.hidden) return;
  const wait = b.band && b.min_time ? Math.max(0, Math.ceil((Date.parse(b.until) - Date.now()) / 1000)) : 0;
  let text = wait > 0 ? `Stay on ${b.band} m ${Math.floor(wait / 60)}:${String(wait % 60).padStart(2, "0")}` : "Band change OK";
  if (b.per_hour) text += ` · ${b.changes}/${b.per_hour} changes this hour`;
  const here = b.entry_band;
  const breaks = b.band && here && here !== b.band && (wait > 0 || (b.per_hour && b.changes >= b.per_hour));
  el.textContent = text;
  el.className = "bandchange " + (breaks ? "danger" : wait > 0 ? "" : "ok");
}

// tuneSpot tunes radio 1 to a spot and puts its call in the entry line
// (a click in the band map, Ctrl+Up / Ctrl+Down).
function tuneSpot(s) {
  api("POST", "/api/qsy", { radio: 1, freq: s.FreqKHz }).catch(() => {});
  $("call").value = s.Call;
  $("freq").value = s.FreqKHz.toFixed(1);
  check();
  $("call").focus();
}

// nextSpot tunes to the next spot of a station still to work above or
// below the entry frequency.
function nextSpot(up) {
  const freq = parseFloat($("freq").value) || 0;
  return api("GET", `/api/bandmap/next?freq=${freq}&up=${up ? 1 : 0}`).then(tuneSpot, (x) => setStatus(x.message));
}

// sendsExchange mirrors the desktop: Ins or F2 when running, F4 or F2 in S&P.
const sendsExchange = (key, running) => (running ? ["INS", "2"] : ["4", "2"]).includes(key);

async function sendKey(key) {
  if ($("call").value.trim() && sendsExchange(key, state.running)) state.exchSent = true;
  const e = entry();
  try {
    const r = await api("POST", "/api/message", { key, entry: e });
    // Not when another call was typed meanwhile.
    if (e.call && entry().call === e.call) state.sent = r.sent || state.sent;
    setStatus(r.warning ? r.warning + " — " + r.text : r.text);
    return r.text;
  } catch (err) { setStatus(err.message); }
}

// Enter Sends Message: with no call send CQ (F1); with a call whose
// exchange has not gone out yet, fill the reports, send call + exchange
// (Ins) or in S&P my call (F4) and move to the first empty exchange field;
// with an exchange field still missing send that again; with everything
// filled send TU (+) or the exchange (F2) and log.
async function enterPressed() {
  if (qsyFromCall()) return;
  if ($("call").value.trim()) fillReports();
  const e = entry();
  const missing = state.fields.filter((f) => f.mandatory && !e[f.name.toLowerCase()]);
  if (!e.call) return state.running ? sendKey("1") : null;
  if (!state.exchSent || missing.length) {
    const next = missing[0] || state.fields.find((f) => !$("f_" + f.name).value.trim());
    if (next) $("f_" + next.name).focus();
    return sendKey(state.running ? "INS" : "4");
  }
  if (state.running) await sendKey("PLUS"); else await sendKey("2");
  await logQSO();
}

// defaultRST mirrors scoring.DefaultRST for the common modes.
const defaultRST = (mode) => (["SSB", "AM", "FM", "PH", "USB", "LSB"].includes(mode) ? "59" : "599");

// fillReports puts the default report into empty RST fields when the
// cursor leaves the call.
function fillReports() {
  for (const id of ["rst", "rstRcvd"]) if (!$(id).value.trim()) $(id).value = defaultRST($("mode").value);
}

// qsyFromCall handles a frequency typed in the call field and Enter.
function qsyFromCall() {
  const v = $("call").value.trim();
  if (!/^\d{4,}$/.test(v)) return false;
  $("freq").value = parseFloat(v).toFixed(1);
  $("call").value = "";
  api("POST", "/api/qsy", { radio: 1, freq: parseFloat(v) }).catch(() => {});
  setStatus(v + " kHz");
  return true;
}

function nextField() {
  if (document.activeElement.id === "call" && $("call").value.trim()) fillReports();
  const order = ["call", ...state.fields.map((f) => "f_" + f.name)];
  const i = order.indexOf(document.activeElement.id);
  $(order[(i + 1) % order.length]).focus();
}

// tabField moves to the next entry-line input on Tab, the one before on
// Shift+Tab, going round from the last to the first, so the focus stays in
// the line; leaving the call fills in the reports, as Space does.
function tabField(back) {
  if (document.activeElement.id === "call" && $("call").value.trim()) fillReports();
  const order = [...document.querySelectorAll("#entryForm input")];
  const i = order.indexOf(document.activeElement);
  order[(i + (back ? order.length - 1 : 1)) % order.length].focus();
}

document.addEventListener("keydown", async (ev) => {
  if ($("logView").hidden || document.querySelector("dialog[open]")) return;
  const k = ev.key;
  // ev.code, not ev.key, for Alt shortcuts: on macOS Option-W types "∑".
  const alt = (letter) => ev.altKey && ev.code === "Key" + letter;
  if (/^F[1-7]$/.test(k)) { ev.preventDefault(); return sendKey(k.slice(1)); }
  if (k === "Insert") { ev.preventDefault(); return sendKey("INS"); }
  // In a note field (free text) Space and + are typed.
  const inNote = document.activeElement.classList.contains("note");
  if (k === "+" && !inNote && document.activeElement.tagName === "INPUT" && document.activeElement.closest("#entryForm")) { ev.preventDefault(); await sendKey("PLUS"); return logQSO(); }
  if (k === "Escape") { ev.preventDefault(); api("POST", "/api/abort"); return setStatus("TX stopped"); }
  if (k === "Enter" && document.activeElement.closest("#entryForm")) {
    ev.preventDefault();
    return ev.ctrlKey ? logQSO() : enterPressed();
  }
  if (k === " " && !inNote && document.activeElement.closest("#entryForm") && document.activeElement.tagName === "INPUT") { ev.preventDefault(); return nextField(); }
  if (k === "Tab" && !ev.ctrlKey && !ev.altKey && !ev.metaKey && document.activeElement.closest("#entryForm") && document.activeElement.tagName === "INPUT") { ev.preventDefault(); return tabField(ev.shiftKey); }
  if (alt("W")) { ev.preventDefault(); return wipe(); }
  if (alt("N")) { ev.preventDefault(); return noteSelected(); }
  if (alt("R")) { ev.preventDefault(); return setRunning(!state.running); }
  if (alt("P")) { ev.preventDefault(); const e = entry(); return api("POST", "/api/spot", { call: e.call, freq: e.freq }).then(() => setStatus("spotted " + e.call), (x) => setStatus(x.message)); }
  if (alt("L")) { ev.preventDefault(); return lookupCall(entry().call); }
  if (ev.ctrlKey && (k === "ArrowUp" || k === "ArrowDown")) { ev.preventDefault(); return nextSpot(k === "ArrowUp"); }
  if (k === "PageUp" || k === "PageDown") { ev.preventDefault(); api("POST", "/api/speed", { delta: k === "PageUp" ? 2 : -2 }).then((r) => setStatus(r.wpm + " WPM"), (x) => setStatus(x.message)); }
});

async function setRunning(on) {
  state.running = on;
  $("opmode").textContent = on ? "RUN" : "S&P";
  await api("POST", "/api/run", { running: on });
  refreshBandChange();
  renderFKeys();
}

async function renderFKeys() {
  const msgs = await api("GET", "/api/messages");
  const el = $("fkeys");
  el.innerHTML = "";
  for (const k of ["1", "2", "3", "4", "5", "6", "7", "INS", "PLUS"]) {
    const b = document.createElement("button");
    const text = msgs[(state.running ? "" : "SP_") + "CWMessage" + k] || "";
    b.textContent = (k.length === 1 ? "F" + k : k) + " " + text;
    b.title = text;
    b.onclick = (ev) => { ev.preventDefault(); sendKey(k); };
    el.appendChild(b);
  }
}

// ---------- panels ----------

async function refreshLog() {
  const qsos = await api("GET", "/api/qsos");
  state.qsos = qsos;
  const tb = $("log").querySelector("tbody");
  tb.innerHTML = "";
  for (const q of qsos.slice(-300).reverse()) {
    const tr = document.createElement("tr");
    if (q.Calc.Dupe) tr.className = "dupe"; else if (q.Calc.Invalid) tr.className = "invalid";
    if (q.ID === state.selected) tr.classList.add("selected");
    if (q.Note) tr.title = "Note: " + q.Note;
    const mult = q.Calc.Mults.filter((m, i) => q.Calc.MultKey & (1 << i)).join(" ");
    const exch = [q.Rcvd, q.RecInfo, q.RecInfo2, q.RecInfo3].filter(Boolean).join(" ");
    for (const v of [q.ID, q.Time.slice(11, 16), q.Band, q.Mode, q.Call, q.RST, q.RSTRcvd, q.Nr, exch, q.Calc.Points, mult]) {
      const td = document.createElement("td"); td.textContent = v; tr.appendChild(td);
    }
    if (mult) tr.lastChild.className = "newmult";
    tr.onclick = () => {
      // A click selects the QSO (Alt+N notes it); a second click unselects.
      state.selected = state.selected === q.ID ? 0 : q.ID;
      for (const r of tb.querySelectorAll("tr.selected")) r.classList.remove("selected");
      if (state.selected) tr.classList.add("selected");
    };
    tr.ondblclick = () => editQSO(q);
    tr.oncontextmenu = (e) => openMenu(e, qsoMenu(q));
    tb.appendChild(tr);
  }
}

// noteSelected opens the note of the QSO selected in the log (Alt+N), or
// of the last QSO when none is.
function noteSelected() {
  const q = state.qsos.find((x) => x.ID === state.selected) || state.qsos[state.qsos.length - 1];
  if (!q) return setStatus("the log is empty");
  noteQSO(q);
}

// noteQSO adds, changes or removes (when emptied) the note on a QSO.
function noteQSO(q) {
  const f = $("noteForm");
  f.innerHTML = `<h2>Note on QSO ${q.ID} with ${esc(q.Call)}</h2>` +
    `<label>Note<input name="note" size="40" maxlength="255" placeholder="empty: no note" value="${esc(q.Note || "")}"></label>` +
    '<div class="buttons"><button value="cancel">Cancel</button><button value="save" class="primary">Save</button></div>';
  const dlg = $("noteDlg");
  dlg.returnValue = "";
  dlg.showModal();
  f.elements.note.focus();
  dlg.onclose = async () => {
    if (dlg.returnValue !== "save") return $("call").focus();
    const note = f.elements.note.value.trim();
    try {
      await api("PUT", "/api/qso/" + q.ID, { ...q, Note: note, Base: q });
      setStatus(`QSO ${q.ID} with ${q.Call}: ${note ? "note saved" : "note removed"}`);
    } catch (e) { setStatus(e.message); }
    $("call").focus();
  };
}

// Exchange columns of a QSO and the contest field each one shows.
const exchangeColumns = { Rcvd: "RCVD", RecInfo: "RECINFO", RecInfo2: "RECINFO2", RecInfo3: "RECINFO3" };

// editQSO is the QSO edit window. After a conflict it opens again with
// what was typed and a note.
function editQSO(q, typed = q, note = "") {
  const label = Object.fromEntries(state.fields.map((f) => [f.name, f.label]));
  const rows = [["Call", "Call"], ["Time", "Time (UTC)"], ["FreqKHz", "Freq kHz"], ["Mode", "Mode"], ["RST", "RST sent"], ["RSTRcvd", "RST rcvd"], ["Nr", "Nr sent"]];
  for (const [col, field] of Object.entries(exchangeColumns)) if (label[field] || q[col]) rows.push([col, label[field] || col]);
  rows.push(["Operator", "Operator"], ["Note", "Note"]);
  const value = (k) => (k === "Time" ? typed.Time.slice(0, 19).replace("T", " ") : typed[k]);
  const f = $("qsoForm");
  f.innerHTML = `<h2 class="span2">QSO ${q.ID}</h2>` + (note ? `<p class="span2">${esc(note)}</p>` : "") +
    rows.map(([k, l]) => `<label>${esc(l)}<input name="${k}" value="${esc(value(k))}"></label>`).join("") +
    `<label class="check span2"><input type="checkbox" name="XQSO" ${typed.XQSO ? "checked" : ""}> X-QSO (not counted)</label>` +
    '<div class="span2 buttons"><button value="save" class="primary">Save</button><button value="cancel">Cancel</button>' +
    '<button type="button" id="qsoDelete" class="danger">Delete</button></div>';
  const dlg = $("qsoDlg");
  $("qsoDelete").onclick = (ev) => {
    // Two clicks to delete: dialogs cannot use confirm() in the desktop window.
    if (ev.target.dataset.armed) return dlg.close("delete");
    ev.target.dataset.armed = "1";
    ev.target.textContent = "Click again to delete";
  };
  dlg.returnValue = "";
  dlg.showModal();
  dlg.onclose = async () => {
    try {
      if (dlg.returnValue === "delete") return void (await api("DELETE", "/api/qso/" + q.ID));
      if (dlg.returnValue !== "save") return;
      const out = { ...q, XQSO: f.elements.XQSO.checked };
      for (const [k] of rows) out[k] = f.elements[k].value.trim();
      out.Call = out.Call.toUpperCase();
      const notes = new Set(state.fields.filter((x) => x.note).map((x) => x.name));
      for (const [col, field] of Object.entries(exchangeColumns)) if (typeof out[col] === "string" && !notes.has(field)) out[col] = out[col].toUpperCase();
      out.Mode = out.Mode.toUpperCase();
      out.FreqKHz = parseFloat(out.FreqKHz) || 0;
      out.Nr = parseInt(out.Nr, 10) || 0;
      const t = new Date(out.Time.replace(" ", "T") + (/[zZ]|[+-]\d\d:?\d\d$/.test(out.Time) ? "" : "Z"));
      if (isNaN(t)) throw new Error("time must be YYYY-MM-DD HH:MM:SS");
      out.Time = t.toISOString().replace(".000", "");
      try {
        await api("PUT", "/api/qso/" + q.ID, { ...out, Base: q });
      } catch (e) {
        if (!e.data || !e.data.now) throw e;
        editQSO(e.data.now, out, e.message); // Save again replaces it
      }
    } catch (e) { setStatus(e.message); }
  };
}

async function refreshSummary() {
  const s = await api("GET", "/api/summary");
  const t = $("summary");
  const head = ["", "QSO", "Dup", ...s.mult_names, "Pts", "Avg"];
  const row = (r) => [r.Key, r.QSOs, r.Dupes, ...r.Mults.map((m) => Math.round(m)), Math.round(r.Points), r.avg.toFixed(2)];
  t.innerHTML = "<tr>" + head.map((h) => `<th>${esc(h)}</th>`).join("") + "</tr>" +
    [...s.rows, s.total].map((r) => "<tr>" + row(r).map((v) => `<td>${esc(v)}</td>`).join("") + "</tr>").join("");
  $("score").textContent = "Score " + Math.round(s.score).toLocaleString();
}

async function refreshRate() {
  // The Rate window: caption / value rows, a group starts a new block.
  const r = await api("GET", "/api/rate");
  $("rate").innerHTML = r.rows.map((row) =>
    `<tr${row.group ? ' class="group"' : ""}><td>${esc(row.label)}</td><td class="num"><b>${esc(row.value)}</b></td></tr>`).join("");
}

// refreshSolar fills the Solar data panel: the readings in two columns,
// HF conditions by day and night, VHF conditions, coloured by level. The
// server asks the service at most hourly.
async function refreshSolar() {
  const el = $("solar");
  let a;
  try { a = await api("GET", "/api/app/solar"); } catch (x) { el.textContent = x.message; return; }
  if (!a.ok) { el.textContent = a.error ? "No solar data: " + a.error : "No solar data yet."; return; }
  const v = a.view;
  const val = (text, level) => `<td class="v ${level || ""}">${esc(text)}</td>`;
  const pairs = [];
  for (let i = 0; i < v.lines.length; i += 2) {
    pairs.push("<tr>" + v.lines.slice(i, i + 2).map((l) => `<td>${esc(l.label)}</td>${val(l.value, l.level)}`).join("") + "</tr>");
  }
  let html = `<table>${pairs.join("")}</table>`;
  if (v.bands.length) {
    html += "<h3>HF conditions</h3><table><tr><td>Bands</td><td class=\"v\">Day</td><td class=\"v\">Night</td></tr>" +
      v.bands.map((b) => `<tr><td>${esc(b.bands)}</td>${val(b.day, b.day_level)}${val(b.night, b.night_level)}</tr>`).join("") + "</table>";
  }
  if (v.vhf.length) {
    html += "<h3>VHF conditions</h3><table>" + v.vhf.map((l) => `<tr><td>${esc(l.label)}</td>${val(l.value, l.level || "closed")}</tr>`).join("") + "</table>";
  }
  const updated = v.updated && !v.updated.startsWith("0001") ? "Updated " + v.updated.slice(0, 16).replace("T", " ") + "Z · " : "";
  html += `<div class="foot">${esc(updated + v.source)}${a.error ? " · could not refresh, showing the last reading" : ""}</div>`;
  el.innerHTML = html;
}

// multsOpen are the multiplier lists the operator opened, by position;
// the first starts open.
const multsOpen = new Set([0]);

async function refreshMults() {
  const tables = await api("GET", "/api/mults");
  state.multCount = tables.length;
  $("mults").innerHTML = tables.map((t, i) => `<details data-i="${i}"${multsOpen.has(i) ? " open" : ""}><summary>${esc(t.name)} (${t.values.filter((v) => v.bands.length).length}/${t.values.length})</summary>` +
    '<div class="calls">' + t.values.map((v) => `<span title="${esc((v.description || "") + " " + v.bands.join(","))}" style="${v.bands.length ? "" : "color:var(--mult)"}">${esc(v.value)}</span>`).join("") + "</div></details>").join("");
  for (const d of $("mults").querySelectorAll("details")) d.ontoggle = () => { if (d.open) multsOpen.add(+d.dataset.i); else multsOpen.delete(+d.dataset.i); };
}

// multsMenu is the Multipliers panel's menu.
const multsMenu = () => [
  ["Open all", () => { for (let i = 0; i < (state.multCount || 0); i++) multsOpen.add(i); refreshMults(); }],
  ["Close all", () => { multsOpen.clear(); refreshMults(); }],
];

// spotSections are the band map's mode headings (cluster.SectionTitle).
const spotSections = { CW: "CW", PH: "SSB", RY: "RTTY", DG: "Digital" };

async function refreshBandmap() {
  const b = state.bmBand || (state.radio && state.radio.band) || (state.contest.bands || [])[0] || "20";
  const spots = await api("GET", "/api/bandmap?band=" + encodeURIComponent(b) + "&sort=" + encodeURIComponent(state.bmSort || ""));
  const el = $("bandmap");
  el.innerHTML = "";
  let mode = null;
  for (const s of spots || []) {
    if (s.Mode !== mode) { // the spots come grouped by mode
      mode = s.Mode;
      const h = document.createElement("div");
      h.className = "spotmode";
      h.textContent = spotSections[mode] || "Other";
      el.appendChild(h);
    }
    const d = document.createElement("div");
    d.className = "spot s" + s.Status;
    d.textContent = `${s.FreqKHz.toFixed(1)}  ${s.Call.padEnd(10)}  ${s.Time.slice(11, 16)}  ${s.Spotter}`;
    d.onclick = () => tuneSpot(s);
    d.spot = s;
    el.appendChild(d);
  }
}

// bandmapMenu is the band map's right-click menu, as in the desktop: the
// spot's items when one was clicked, the order and the modes shown (a
// networked log's spots are filtered on the server), Clear band map and
// the cluster settings.
async function bandmapMenu(e) {
  let f;
  try { f = await api("GET", "/api/app/bandmap"); } catch (x) { setStatus(x.message); return null; }
  const save = async (opts) => {
    try { state.bmSort = (await api("PUT", "/api/app/bandmap", opts)).sort; } catch (x) { setStatus(x.message); }
    refreshBandmap();
  };
  const s = e.target.closest(".spot")?.spot;
  const items = s ? [["Tune to spot", () => tuneSpot(s)], ["Look up callsign", () => lookupCall(s.Call)], "-"] : [];
  items.push({ note: "Sort by" }, ...f.sorts.map((o) => [o.label, () => save({ sort: o.id }), { checked: o.id === f.sort }]), "-");
  if (f.networked) items.push({ note: "Spot modes are chosen on the network server" });
  else {
    items.push(...f.modes.map((m) => ["Show " + m.label, () => save({ hide: f.hide.includes(m.id) ? f.hide.filter((h) => h !== m.id) : [...f.hide, m.id] }), { checked: !f.hide.includes(m.id) }]));
    items.push(["Show all modes", () => save({ hide: [] }), { disabled: !f.hide.length }]);
  }
  items.push("-", ["Clear band map", () => api("DELETE", "/api/bandmap").then(refreshBandmap, (x) => setStatus(x.message))],
    "-", ["Cluster settings…", () => openSettings("Cluster")]);
  return items;
}

// Clicking elsewhere or Escape closes the context menu.
document.addEventListener("mousedown", (e) => { if (!$("ctxMenu").contains(e.target)) $("ctxMenu").hidden = true; });
document.addEventListener("keydown", (e) => { if (e.key === "Escape") $("ctxMenu").hidden = true; });

// openMenu shows a right-click menu at the mouse, in the desktop's order
// (what was clicked, the options with check marks, the actions, the
// settings). Items are [label, action, {checked, disabled}], "-" for a
// separator, or {note} for a heading.
function openMenu(e, items) {
  e.preventDefault();
  const menu = $("ctxMenu");
  menu.innerHTML = items.map((it, i) => it === "-" ? "<hr>" : it.note !== undefined ? `<div class="note">${esc(it.note)}</div>` :
    `<button type="button" data-i="${i}"${it[2]?.disabled ? " disabled" : ""}><span class="tick">${it[2]?.checked ? "✓" : ""}</span>${esc(it[0])}</button>`).join("");
  menu.onchange = null;
  menu.onclick = (ev) => {
    const i = ev.target.closest("button")?.dataset.i;
    if (i === undefined) return;
    menu.hidden = true;
    items[i][1]();
  };
  menu.hidden = false;
  menu.style.left = Math.min(e.clientX, innerWidth - menu.offsetWidth - 4) + "px";
  menu.style.top = Math.min(e.clientY, innerHeight - menu.offsetHeight - 4) + "px";
}

// onMenu gives an element a right-click menu; build makes its items
// from the event (it may wait for the server). Text fields keep the
// browser's own menu.
function onMenu(el, build) {
  el.addEventListener("contextmenu", async (e) => {
    if (e.target.closest("input, textarea, select")) return;
    e.preventDefault();
    const items = await build(e);
    if (items && items.length) openMenu(e, items);
  });
}

// callMenu is a callsign's menu in the check windows.
const callMenu = (c) => [
  ["Put in entry line", () => { $("call").value = c; check(); $("call").focus(); }],
  ["Look up callsign", () => lookupCall(c)],
];

// qsoMenu is a QSO's menu in the log.
function qsoMenu(q) {
  return [["Edit QSO…", () => editQSO(q)],
    ["Note on QSO…", () => noteQSO(q)],
    ...(q.RecFile > 0 ? [["Play recording", () => api("POST", `/api/qso/${q.ID}/play`).catch((x) => setStatus(x.message))]] : []),
    "-",
    ["Exclude from score (X-QSO)", () => api("PUT", "/api/qso/" + q.ID, { ...q, XQSO: !q.XQSO })
      .then(() => setStatus(`QSO ${q.ID} with ${q.Call}: X-QSO ${q.XQSO ? "off" : "on"}`), (x) => setStatus(x.message)), { checked: q.XQSO }],
    ["Look up callsign", () => lookupCall(q.Call)]];
}

// ---------- recorder ----------

// The Recorder panel: Start, Stop and the time recorded, counted here
// from the server's seconds between its updates.
const recorder = { seconds: 0, since: 0, recording: false };

const hms = (s) => `${Math.floor(s / 3600)}:${String(Math.floor(s / 60) % 60).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}`;

async function refreshRecorder() {
  let r;
  try { r = await api("GET", "/api/recorder"); } catch (x) { $("recStatus").textContent = x.message; return; }
  Object.assign(recorder, { seconds: r.seconds, since: Date.now(), recording: r.recording });
  $("recStart").disabled = r.recording;
  $("recStop").disabled = !r.recording;
  $("recDot").classList.toggle("on", r.recording);
  const st = $("recStatus");
  st.classList.toggle("error", !!r.error && !r.recording);
  st.textContent = r.error && !r.recording ? r.error :
    !r.configured ? "Choose the radio audio and the microphone in the recorder settings (right-click)." :
    r.recording ? `Recording to ${r.file} · ${diskPerHour(r.bitrate_kbps)}` :
    r.file ? "Stopped · last file " + r.file : "Stopped · " + diskPerHour(r.bitrate_kbps);
  if (r.error && !r.recording) setStatus(r.error);
  tickRecorder();
}

function tickRecorder() {
  const extra = recorder.recording ? Math.floor((Date.now() - recorder.since) / 1000) : 0;
  $("recTime").textContent = hms(recorder.seconds + extra);
}

async function recorderAction(what) {
  try { await api("POST", "/api/recorder/" + what); } catch (x) { setStatus(x.message); }
  refreshRecorder();
  $("call").focus();
}

// clusterMenu is the Cluster panel's menu. On a network server the
// server connects to the clusters, so there is nothing to connect.
function clusterMenu() {
  const node = $("clusterNode").value.trim();
  const clear = ["Clear output", () => { clusterOut = []; $("cluster").textContent = ""; }];
  if (clusterVia) return [clear, "-", ["Cluster settings…", () => openSettings("Cluster")]];
  return [
    ["Connect", () => api("POST", "/api/cluster/connect", { node }).then(() => setStatus("cluster connected"), (x) => setStatus(x.message)), { disabled: !node }],
    ["Disconnect", () => api("POST", "/api/cluster/disconnect").then(() => setStatus("cluster disconnected"), (x) => setStatus(x.message))],
    ["Clear output", () => { clusterOut = []; $("cluster").textContent = ""; }],
    "-", ["Cluster settings…", () => openSettings("Cluster")]];
}

// refreshClusterState shows, on a network server, the server's cluster
// connections in place of the node to connect to.
let clusterVia = "";
async function refreshClusterState() {
  const st = await api("GET", "/api/cluster").catch(() => ({ via: "" }));
  clusterVia = st.via;
  $("clusterForm").hidden = !!clusterVia;
  $("clusterVia").hidden = !clusterVia;
  $("clusterVia").textContent = clusterVia;
  $("clusterLine").placeholder = clusterVia ? "command for the server's cluster, e.g. SH/DX" : "cluster command";
}

// networkMenu is the Network panel's menu: going offline or online,
// comparing the logs and the chat while the log is on a server.
async function networkMenu() {
  const link = await api("GET", "/api/network/link").catch(() => ({ joined: false }));
  const settings = ["Network settings…", () => openSettings("Multi-op network")];
  if (!link.joined) return [{ note: "Not on a network server" }, "-", settings];
  const offline = link.state === "offline";
  return [
    [offline ? "Go online" : "Go offline", () => api("POST", "/api/network/online", { online: offline }).catch((x) => setStatus(x.message))],
    ["Compare logs", () => api("POST", "/api/network/resync").then(() => setStatus("comparing the log with the server"), (x) => setStatus(x.message))],
    ["Message to chat…", () => $("talk").focus()],
    "-", settings];
}

// refreshPartners shows above the entry line what the partner stations
// (paired by the network server) are typing: "P: RUN2 W1AW".
async function refreshPartners() {
  const list = await api("GET", "/api/network/partners").catch(() => []);
  const el = $("partners");
  el.hidden = !list.length;
  el.innerHTML = '<span class="p">P:</span>' + list.map((p) => `<span class="stn">${esc(p.station)}</span>` +
    (!p.online ? '<i class="none">offline</i>' : p.call ? `<b>${esc(p.call)}</b>` : '<span class="none">—</span>')).join("");
}

// The call being typed goes to the partner stations whenever it changes,
// also when the page clears it after logging; the server side passes on
// only the latest.
let typedSent = "";
setInterval(() => {
  if ($("logView").hidden) return;
  const call = $("call").value.trim().toUpperCase();
  if (call === typedSent) return;
  typedSent = call;
  api("POST", "/api/network/typing", { call }).catch(() => {});
}, 150);

// flashChat lights the Network panel once for a chat line from another
// station, as the desktop's Network window does.
let ownStation = null;
async function flashChat(lines) {
  ownStation ??= (await api("GET", "/api/network/link").catch(() => ({}))).station || "";
  if (!lines.some((c) => c.from !== ownStation)) return;
  const panel = $("network").closest("section");
  panel.classList.remove("flash");
  void panel.offsetWidth; // restart the animation for a line soon after another
  panel.classList.add("flash");
}

async function refreshNetwork() {
  const st = await api("GET", "/api/network");
  $("network").innerHTML = st.length ? "<table>" + st.map((s) => `<tr><td>${esc(s.id)}</td><td>${esc(s.op)}</td><td>${esc(s.band)}</td><td>${esc(s.mode)}</td><td>${s.online ? (s.run ? "RUN" : "S&amp;P") + (s.tx ? " TX" : "") : "off"}</td><td>${esc(s.qsos)}</td></tr>`).join("") + "</table>" : "Not on a network server (join one from the desktop program)";
}

// ---------- world map ----------

// worldMap holds the map options (the desktop's context menu), radio 2's
// frequency, the station in the entry line and the pending redraw.
const worldMap = { opts: null, freq2: "", call: "", grid: "", key: "", timer: 0, seq: 0, frame: null, url: "", plain: "" };

const gridRe = /^[A-R]{2}[0-9]{2}([A-X]{2})?$/i;

// exchangeGrid is a locator typed in the exchange fields (app.ExchangeGrid).
function exchangeGrid(e) {
  for (const f of state.fields) for (const w of (e[f.name.toLowerCase()] || "").split(/\s+/)) if (gridRe.test(w)) return w;
  return "";
}

// worldMapFollow marks the station in the entry line once typing pauses.
function worldMapFollow(e) {
  const call = e.call.length >= 2 ? e.call : "", grid = exchangeGrid(e);
  if (call + " " + grid === worldMap.key) return;
  worldMap.key = call + " " + grid;
  worldMap.call = call;
  worldMap.grid = grid;
  worldMapLater();
}

// worldMapBar is the info bar: the entry's call, bearing, country and
// distance, or the home station while no call is typed.
function worldMapBar(res) {
  const where = (l) => (l.grid ? `${l.grid} (${l.source})` : "country");
  const km = (n) => Math.round(n).toString().replace(/\B(?=(\d{3})+(?!\d))/g, " ");
  const p = res.partner, h = res.home;
  if (!p) return h.ok ? `${h.call}  home  ${h.country}  ${where(h)}` : `${h.call}  home station not located`;
  if (!p.ok) return `${p.call}  unknown country`;
  return `${p.call}  Az ${Math.round(p.bearing)}°  ${p.country}  ${km(p.km)} km  ${where(p)}`;
}

async function refreshWorldMap() {
  const img = $("worldmap");
  if (!worldMap.opts) {
    worldMap.opts = await api("GET", "/api/app/worldmap");
  }
  const azimuthal = worldMap.opts.projection === "azimuthal";
  let w = Math.max(160, img.parentElement.clientWidth - 24), h = Math.round(w / 2);
  if (azimuthal) w = h = Math.min(w, 320);
  img.style.width = azimuthal ? w + "px" : "";
  const dpr = window.devicePixelRatio || 1;
  const who = { call: worldMap.call, grid: worldMap.grid };
  const q = new URLSearchParams({ w: Math.round(w * dpr), h: Math.round(h * dpr), freq: $("freq").value, freq2: worldMap.freq2, ...who });
  const seq = ++worldMap.seq;
  // With prefixes, the same picture without them is fetched too: moves
  // use it, so that text is not magnified while the map zooms.
  const get = (extra) => fetch("/api/app/worldmap.png?" + q + extra, { cache: "no-store" }).then(async (res) => {
    if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || res.statusText);
    return { frame: JSON.parse(res.headers.get("X-Map-Frame") || "null"), url: URL.createObjectURL(await res.blob()) };
  });
  Promise.all([get(""), worldMap.opts.prefixes ? get("&plain=1") : null]).then(([full, plain]) => {
    if (seq !== worldMap.seq) { // a newer picture is on its way
      URL.revokeObjectURL(full.url);
      if (plain) URL.revokeObjectURL(plain.url);
      return;
    }
    worldMapShow(full.url, plain ? plain.url : full.url, full.frame);
    $("worldmapMsg").textContent = "";
  }).catch((x) => { $("worldmapMsg").textContent = x.message; });
  api("GET", "/api/app/worldmap/locate?" + new URLSearchParams(who)).then((res) => { $("worldmapBar").textContent = worldMapBar(res); }, () => {});
}

// mapMove is how the previous picture's fractions of the image map onto
// the next one's (next = previous × s + t, per axis), or null when the two
// show the same part of the earth or cannot be blended. Frames are
// worldmap.Frame: a lon/lat window, or an azimuthal centre and radius.
function mapMove(a, b) {
  if (!a || !b || (a.max_dist > 0) !== (b.max_dist > 0)) return null;
  let m;
  if (b.max_dist > 0) {
    if (JSON.stringify(a.center) !== JSON.stringify(b.center)) return null;
    const s = a.max_dist / b.max_dist;
    m = { sx: s, sy: s, tx: 0.5 - 0.5 * s, ty: 0.5 - 0.5 * s };
  } else {
    const sx = a.lon_span / b.lon_span, sy = a.lat_span / b.lat_span;
    const dMid = ((a.mid - b.mid + 540) % 360) - 180;
    m = { sx, sy, tx: 0.5 - 0.5 * sx + dMid / b.lon_span, ty: (b.north - a.north) / b.lat_span };
  }
  const still = Math.abs(m.sx - 1) < 1e-6 && Math.abs(m.sy - 1) < 1e-6 && Math.abs(m.tx) < 1e-6 && Math.abs(m.ty) < 1e-6;
  return still ? null : m;
}

const mapCSS = (m) => `translate(${m.tx * 100}%, ${m.ty * 100}%) scale(${m.sx}, ${m.sy})`;

// worldMapShow puts a new picture in place: url, and plainURL the same
// without country prefixes (the same URL when there are none). When it
// shows another part of the earth, the old picture moves and zooms into
// its place over a quarter second while the new one comes from where it
// lay in the old: the one covering less of the earth fades on top of the
// other. Both move without prefixes, which appear when the move ends.
function worldMapShow(url, plainURL, frame) {
  const img = $("worldmap");
  const prevURL = worldMap.url, prevPlain = worldMap.plain;
  worldMap.url = url;
  worldMap.plain = plainURL;
  const m = mapMove(worldMap.frame, frame);
  worldMap.frame = frame;
  document.querySelectorAll(".wmstage img.wmold").forEach((o) => o.remove());
  img.getAnimations().forEach((a) => a.cancel());
  const drop = (...urls) => new Set(urls).forEach((u) => { if (u && u !== url && u !== plainURL) URL.revokeObjectURL(u); });
  if (!m || !prevURL || matchMedia("(prefers-reduced-motion: reduce)").matches) {
    img.src = url;
    drop(prevURL, prevPlain);
    return;
  }
  const old = document.createElement("img");
  old.className = "wmold";
  old.src = prevPlain || prevURL;
  old.style.width = img.offsetWidth + "px";
  old.style.height = img.offsetHeight + "px";
  const zoomIn = m.sx * m.sy > 1; // the new picture shows less of the earth
  old.style.zIndex = zoomIn ? 0 : 2;
  img.style.zIndex = 1;
  img.parentElement.appendChild(old);
  img.src = plainURL;
  const timing = { duration: 250, easing: "cubic-bezier(0.22, 1, 0.36, 1)" };
  const back = { sx: 1 / m.sx, sy: 1 / m.sy, tx: -m.tx / m.sx, ty: -m.ty / m.sy };
  img.animate([{ transform: mapCSS(back), opacity: zoomIn ? 0 : 1 }, { transform: "none", opacity: 1 }], timing)
    .finished.then(() => { img.src = url; }, () => {});
  old.animate([{ transform: "none", opacity: 1 }, { transform: mapCSS(m), opacity: zoomIn ? 1 : 0 }], timing)
    .finished.then(() => { old.remove(); drop(prevURL, prevPlain); }, () => {});
}

// worldMapLater redraws once a burst of changes (resizing, wheel) pauses.
function worldMapLater() {
  clearTimeout(worldMap.timer);
  worldMap.timer = setTimeout(refreshWorldMap, 200);
}

async function setWorldMap(change) {
  change(worldMap.opts);
  worldMap.opts = await api("PUT", "/api/app/worldmap", worldMap.opts);
  worldMapLater();
}

const worldMapZoom = (f) => setWorldMap((o) => { o.zoom = Math.min(3, Math.max(1, (o.zoom || 1) * f)); });

// worldMapMenu is the map's right-click menu, as in the desktop, its
// submenus as headings.
function worldMapMenu() {
  const o = worldMap.opts;
  if (!o) return null;
  const opt = (label, on, change) => [label, () => setWorldMap(change), { checked: on }];
  const azimuthal = o.projection === "azimuthal";
  return [
    { note: "Day and night" },
    opt("Shade the night side", o.gray_line, (c) => { c.gray_line = !c.gray_line; }),
    opt("Day/night line only", o.terminator_only, (c) => { c.terminator_only = !c.terminator_only; }),
    opt("Civil twilight (sun 6° down)", o.twilight === "civil", (c) => { c.twilight = "civil"; }),
    opt("Nautical twilight (sun 12° down)", o.twilight !== "civil", (c) => { c.twilight = "nautical"; }),
    opt("Ionospheric gray line (D to F layer)", o.df_layer, (c) => { c.df_layer = !c.df_layer; }),
    { note: "Display spotters" },
    opt("None", o.spotters === "none", (c) => { c.spotters = "none"; }),
    opt("On station's band(s)", o.spotters === "band", (c) => { c.spotters = "band"; }),
    opt("On all bands", o.spotters === "all", (c) => { c.spotters = "all"; }),
    { note: "Projection" },
    opt("Mercator", !azimuthal, (c) => { c.projection = "mercator"; }),
    opt("Azimuthal", azimuthal, (c) => { c.projection = "azimuthal"; }),
    "-",
    opt("Country prefixes", o.prefixes, (c) => { c.prefixes = !c.prefixes; }),
    "-",
    opt("Zoom to worked station", o.fit_station, (c) => { c.fit_station = !c.fit_station; }),
    ["Zoom in", () => worldMapZoom(1.2)],
    ["Zoom out", () => worldMapZoom(1 / 1.2)],
  ];
}

function setupWorldMap() {
  // The mouse wheel zooms 5 % per step.
  $("worldmap").addEventListener("wheel", (e) => { e.preventDefault(); worldMapZoom(e.deltaY < 0 ? 1.05 : 0.95); }, { passive: false });
  window.addEventListener("resize", worldMapLater);
}

function refreshAll() { refreshLog(); refreshSummary(); refreshRate(); refreshMults(); refreshBandmap(); refreshNetwork(); refreshPartners(); refreshClusterState(); refreshWorldMap(); refreshBandChange(); refreshContestClock(); }

// ---------- dialogs ----------

// Enter in a dialog's text field presses its primary button (Save), as in
// the desktop app: a plain Enter would press the form's first button,
// which is Cancel. A field that takes Enter itself stops it first.
document.addEventListener("keydown", (e) => {
  if (e.key !== "Enter" || e.defaultPrevented || e.isComposing || e.target.tagName !== "INPUT") return;
  const primary = e.target.closest('dialog form[method="dialog"]')?.querySelector("button.primary");
  if (primary) { e.preventDefault(); primary.click(); }
});

// openStation edits the log's own station in the sections the program
// lays out (app.StationLayout), as the desktop app does. Fields it does
// not show keep their values.
async function openStation() {
  const [st, lay] = await Promise.all([api("GET", "/api/station"), loadLayout()]);
  const f = $("stationForm");
  f.className = "sectioned";
  f.innerHTML = "<h2>Contest and station</h2>" + lay.station.map((sec) =>
    `<fieldset><legend>${esc(sec.title)}</legend>` + sec.fields.map((fl) =>
      `<label>${esc(fl.label) || "&nbsp;"}<input name="${esc(fl.name)}" value="${esc(settingText(getPath(st, fl.name)))}">` +
      (fl.hint ? `<small class="subtle">${esc(fl.hint)}</small>` : "") + "</label>").join("") + "</fieldset>").join("") +
    '<div class="buttons"><button value="cancel">Cancel</button><button value="save" class="primary">Save</button></div>';
  $("stationDlg").showModal();
  $("stationDlg").onclose = async () => {
    if ($("stationDlg").returnValue !== "save") return;
    const out = structuredClone(st);
    for (const sec of lay.station) for (const fl of sec.fields) setPath(out, fl.name, f.elements[fl.name].value.trim());
    out.Call = out.Call.toUpperCase();
    try { await api("PUT", "/api/station", out); location.reload(); } catch (e) { setStatus(e.message); }
  };
}

// messageKeys are the function key messages in key order: F1–F7, Ins, +.
// The run (CQ) message is CWMessage<key>, the S&P one SP_CWMessage<key>.
const messageKeys = [["1", "F1"], ["2", "F2"], ["3", "F3"], ["4", "F4"], ["5", "F5"], ["6", "F6"], ["7", "F7"], ["INS", "Ins"], ["PLUS", "+"]];

// openMessages edits the messages side by side: CQ (run) left, S&P right.
async function openMessages() {
  const msgs = await api("GET", "/api/messages");
  const f = $("msgForm");
  const input = (k) => `<input name="${k}" value="${esc(msgs[k])}">`;
  f.innerHTML = '<span></span><h3>CQ (Run)</h3><h3>S&amp;P</h3>' +
    messageKeys.map(([k, name]) => `<b class="key">${esc(name)}</b>${input("CWMessage" + k)}${input("SP_CWMessage" + k)}`).join("") +
    '<span></span><button value="cancel">Cancel</button><button value="save" class="primary">Save</button>';
  $("msgDlg").showModal();
  $("msgDlg").onclose = async () => {
    if ($("msgDlg").returnValue !== "save") return;
    const out = {};
    for (const k of Object.keys(msgs)) out[k] = f.elements[k].value;
    await api("PUT", "/api/messages", out);
    renderFKeys();
  };
}

// ---------- events ----------

// Spots and cluster lines come in floods (the RBN skimmers): the band map
// and the cluster output are drawn at most every 200 ms.
let bandmapTimer = null;
function bandmapLater() {
  bandmapTimer ??= setTimeout(() => { bandmapTimer = null; refreshBandmap(); }, 200);
}

const clusterKeep = 300; // lines shown
let clusterOut = [], clusterTimer = null;
function addClusterLine(line) {
  clusterOut.push(line);
  if (clusterOut.length > clusterKeep) clusterOut.shift();
  clusterTimer ??= setTimeout(() => {
    clusterTimer = null;
    const p = $("cluster");
    p.textContent = clusterOut.join("\n");
    p.scrollTop = p.scrollHeight;
  }, 200);
}

function connectEvents() {
  const ws = new WebSocket((location.protocol === "https:" ? "wss://" : "ws://") + location.host + "/ws");
  ws.onmessage = (m) => {
    const ev = JSON.parse(m.data);
    switch (ev.type) {
      case "qso": case "delete": case "rescore": refreshAll(); break;
      case "radio":
        if (ev.data.lost) { // the paired station's: its last frequency stays
          state.radio = null;
          $("radio1").textContent = "Radio 1: —";
          break;
        }
        state.radio = ev.data;
        $("radio1").textContent = `Radio ${ev.data.from || ev.data.radio}: ${(ev.data.state.FreqA / 1000).toFixed(1)} ${ev.data.mode}${ev.data.state.TX ? " TX" : ""}`;
        if (!$("freq").matches(":focus")) $("freq").value = (ev.data.state.FreqA / 1000).toFixed(1);
        if (ev.data.mode && [...$("mode").options].some((o) => o.value === ev.data.mode)) $("mode").value = ev.data.mode;
        if (ev.data.radio === 2) worldMap.freq2 = String(ev.data.state.FreqA / 1000);
        break;
      case "spot": bandmapLater(); break;
      case "ownspot":
        worldMapLater();
        if (ev.data.note) setStatus(ev.data.note); // spotted by someone
        break;
      case "cluster_line": addClusterLine(ev.data); break;
      case "network":
        if (ev.data.k === "chat") {
          for (const c of ev.data.chat || []) setStatus(`${c.from}: ${c.text}`);
          flashChat(ev.data.chat || []);
        }
        if (ev.data.k === "typing" || ev.data.k === "stations") refreshPartners();
        if (ev.data.k === "clusters" || ev.data.k === "state") refreshClusterState();
        if (ev.data.k !== "typing") refreshNetwork(); // the Network window has nothing of what is typed
        break;
      case "warning": setStatus(ev.data); break;
      case "recorder": refreshRecorder(); break;
      case "cw": showCW(ev.data); break;
    }
  };
  ws.onclose = () => setTimeout(connectEvents, 2000);
}

// ---------- export / import ----------

const importMessage = (res) => `imported ${res.imported} QSOs` + (res.problems && res.problems.length ? `, ${res.problems.length} problems` : "");

// exportLog downloads the log in a format.
function exportLog(fmt) { location.href = "/api/export?format=" + fmt; }
function importLog() { $("importFile").click(); }

// ---------- settings ----------

// The settings and the contest and station dialogs are drawn from the
// layout the program serves (app.SettingsLayout, app.StationLayout), so
// their pages, labels, choices and hiding rules match the desktop app.
let layoutCache = null;
const loadLayout = async () => (layoutCache ||= await api("GET", "/api/app/layout"));

// getPath and setPath reach a value by its dotted path, e.g. radios.0.model.
const getPath = (obj, path) => path.split(".").reduce((o, k) => (o == null ? undefined : o[k]), obj);
function setPath(obj, path, value) {
  const keys = path.split(".");
  const last = keys.pop();
  keys.reduce((o, k) => o[k], obj)[last] = value;
}
const settingText = (v) => (v === undefined || v === null ? "" : String(v));

// settingInput is one setting's label, input and hint.
function settingInput(f, value, models) {
  const name = `name="${esc(f.path)}"`;
  const ph = f.placeholder ? ` placeholder="${esc(f.placeholder)}"` : "";
  const hint = f.hint ? `<small class="subtle">${esc(f.hint)}</small>` : "";
  const label = (input) => `<label data-path="${esc(f.path)}">${esc(f.label)}${input}${hint}</label>`;
  const text = (attrs) => label(`<input type="text" ${name} value="${esc(settingText(value))}"${ph}${attrs || ""}>`);
  switch (f.kind) {
    case "check":
      return `<label class="check" data-path="${esc(f.path)}"><input type="checkbox" ${name} ${value ? "checked" : ""}> ${esc(f.label)}${hint}</label>`;
    case "number":
      return label(`<input type="number" step="any" ${name} value="${esc(settingText(value))}"${ph}>`);
    case "civ_addr":
      return label(`<input type="text" ${name} data-civ value="${value ? value.toString(16).toUpperCase().padStart(2, "0") : ""}"${ph}>`);
    case "password":
      return label(`<input type="password" ${name} value="${esc(settingText(value))}"${ph}>`);
    case "port":
      return text(' list="ports"');
    case "audio_in":
      return text(' list="audioDevices"');
    case "combo": {
      const id = "dl-" + f.path.replace(/\W/g, "-");
      return text(` list="${id}"`).replace("</label>", `<datalist id="${id}">` + f.choices.map((c) => `<option value="${esc(c.value)}">`).join("") + "</datalist></label>");
    }
    case "choose":
    case "model": {
      // An empty value shows as the first choice; another value not among
      // the choices (typed into settings.json) is kept as an extra one.
      let choices = f.kind === "model" ? [{ value: "", text: "None" }, ...models.map((m) => ({ value: m, text: m }))] : f.choices;
      let cur = settingText(value);
      if (!choices.some((c) => c.value === cur)) {
        if (cur === "") cur = choices[0].value;
        else choices = [{ value: cur, text: cur }, ...choices];
      }
      // The radio models are a long list: a search narrows it (wireOptionSearch).
      const search = f.kind === "model" ? `<input type="search" class="optsearch" data-for="${esc(f.path)}" placeholder="Search, e.g. 7300, FTDX101, Kenwood">` : "";
      // The recorder's bitrate shows the disk space an hour takes (wireBitrateEstimate).
      const est = f.path === "recorder.bitrate_kbps" ? `<small class="subtle" data-estimate="${esc(f.path)}"></small>` : "";
      return label(search + `<select ${name}>` + choices.map((c) => `<option value="${esc(c.value)}" ${c.value === cur ? "selected" : ""}>${esc(c.text)}</option>`).join("") + "</select>" + est);
    }
  }
  return text(); // text and folder: a browser cannot choose a folder
}

// settingsPage is one page of the settings: its sections, the advanced
// ones folded.
function settingsPage(page, cfg, models) {
  return `<div class="setpage" data-page="${esc(page.title)}" hidden>` + page.sections.map((sec) => {
    const body = (sec.hint ? `<p class="subtle span2">${esc(sec.hint)}</p>` : "") + sec.fields.map((f) => settingInput(f, getPath(cfg, f.path), models)).join("");
    return sec.advanced
      ? `<details data-section="${esc(sec.title)}"><summary>${esc(sec.title)}</summary><fieldset>${body}</fieldset></details>`
      : `<fieldset data-section="${esc(sec.title)}"><legend>${esc(sec.title)}</legend>${body}</fieldset>`;
  }).join("") + "</div>";
}

// wireSettingsHiding hides the settings and sections that do not apply to
// the current choices (hide_when), and again whenever a choice changes.
// Hidden settings keep their values.
function wireSettingsHiding(form, pages) {
  const value = (path) => {
    const el = form.elements[path];
    return !el ? undefined : el.type === "checkbox" ? String(el.checked) : el.value;
  };
  const holds = (conds) => (conds || []).some((c) => c.values.includes(value(c.path)));
  const update = () => {
    for (const page of pages) for (const sec of page.sections) {
      const box = form.querySelector(`[data-section="${CSS.escape(sec.title)}"]`);
      if (box) box.hidden = holds(sec.hide_when);
      for (const f of sec.fields) {
        const label = form.querySelector(`[data-path="${CSS.escape(f.path)}"]`);
        if (label) label.hidden = holds(f.hide_when);
      }
    }
  };
  form.addEventListener("change", update);
  update();
}

// wireOptionSearch makes each search box above a select list only the
// options containing every word typed; the chosen one stays listed so a
// search never changes the setting by itself.
function wireOptionSearch(form) {
  for (const inp of form.querySelectorAll("input.optsearch")) {
    const sel = form.elements[inp.dataset.for];
    const all = [...sel.options].map((o) => [o.value, o.textContent]);
    inp.oninput = () => {
      const words = inp.value.toLowerCase().split(/\s+/).filter(Boolean);
      const cur = sel.value;
      sel.innerHTML = all.filter(([v, t]) => v === cur || words.every((w) => t.toLowerCase().includes(w)))
        .map(([v, t]) => `<option value="${esc(v)}" ${v === cur ? "selected" : ""}>${esc(t)}</option>`).join("");
    };
    inp.onkeydown = (e) => { if (e.key === "Enter") e.preventDefault(); }; // Enter would submit the settings
  }
}

// parseCIV reads an Icom address in hex as app.ParseCIVAddr does (7A, 7Ah,
// 0x7A; empty is 0, the model's own); null when it is none.
function parseCIV(s) {
  const t = s.trim().toLowerCase();
  if (!t) return 0;
  const m = t.match(/^(?:0x)?([0-9a-f]+)h?$/);
  const n = m ? parseInt(m[1], 16) : NaN;
  return n <= 0xdf ? n : null;
}

// collectSettings copies the form back into cfg: check boxes as true or
// false, numbers as numbers (a choice too when the setting is one), the
// rest as text. A number left out of settings.json (omitted when 0)
// still goes back as a number.
function collectSettings(cfg, pages, form) {
  for (const page of pages) for (const sec of page.sections) for (const f of sec.fields) {
    const el = form.elements[f.path];
    if (!el) continue;
    const number = f.kind === "number" || (f.kind === "choose" && typeof getPath(cfg, f.path) === "number");
    setPath(cfg, f.path, f.kind === "check" ? el.checked : f.kind === "civ_addr" ? parseCIV(el.value) || 0 : number ? parseFloat(el.value) || 0 : el.value.trim());
  }
  return cfg;
}

// diskPerHour is the disk space an hour of recording takes at a bitrate,
// as the settings and the Recorder panel show it.
const diskPerHour = (kbps) => `about ${Math.round((kbps || 64) * 0.45)} MB per hour`;

// wireBitrateEstimate keeps the estimate next to the bitrate current.
function wireBitrateEstimate(form) {
  for (const el of form.querySelectorAll("[data-estimate]")) {
    const sel = form.elements[el.dataset.estimate];
    const update = () => (el.textContent = diskPerHour(parseInt(sel.value, 10)));
    sel.addEventListener("change", update);
    update();
  }
}

// openSettings opens the settings on the page, or the page of the
// section, named (e.g. "Recorder", "Keyer"), else on the first page.
async function openSettings(name) {
  const [cfg, radios, ports, devices, lay] = await Promise.all([api("GET", "/api/app/settings"), api("GET", "/api/app/radios"),
    api("GET", "/api/app/ports"), api("GET", "/api/app/audio-devices"), loadLayout()]);
  $("ports").innerHTML = ports.map((p) => `<option value="serial:${esc(p)}">`).join("");
  $("audioDevices").innerHTML = devices.map((d) => `<option value="${esc(d)}">`).join("");
  const pages = lay.settings;
  const f = $("settingsForm");
  f.innerHTML = '<h2>Settings</h2><p class="subtle">Saved to ' + esc(app.settings) + ". Hardware and services restart when you save.</p>" +
    '<nav class="setnav">' + pages.map((p) => `<button type="button" data-page="${esc(p.title)}">${esc(p.title)}</button>`).join("") + "</nav>" +
    '<div class="setpages">' + pages.map((p) => settingsPage(p, cfg, radios.models)).join("") + "</div>" +
    '<div class="buttons"><button value="cancel" formnovalidate>Cancel</button><button value="save" class="primary">Save</button></div>';
  const show = (title) => {
    for (const el of f.querySelectorAll(".setpage")) el.hidden = el.dataset.page !== title;
    for (const el of f.querySelectorAll(".setnav button")) el.classList.toggle("active", el.dataset.page === title);
  };
  for (const b of f.querySelectorAll(".setnav button")) b.onclick = () => show(b.dataset.page);
  wireSettingsHiding(f, pages);
  wireOptionSearch(f);
  wireBitrateEstimate(f);
  const dlg = $("settingsDlg");
  dlg.returnValue = "";
  dlg.showModal();
  const page = typeof name === "string" && pages.find((p) => p.title === name || p.sections.some((s) => s.title === name));
  show(page ? page.title : pages[0].title);
  if (page && page.title !== name) f.querySelector(`[data-section="${CSS.escape(name)}"]`)?.scrollIntoView();
  for (const el of f.querySelectorAll("[data-civ]")) el.oninput = () => el.setCustomValidity("");
  f.querySelector('button[value="save"]').onclick = (e) => {
    const bad = [...f.querySelectorAll("[data-civ]")].find((el) => parseCIV(el.value) === null);
    if (!bad) return;
    e.preventDefault(); // stay in the dialog, at the field
    show(bad.closest(".setpage").dataset.page);
    bad.closest("details")?.setAttribute("open", "");
    bad.setCustomValidity("An address from 01 to DF in hex, such as 7A");
    bad.reportValidity();
  };
  dlg.onclose = async () => {
    if (dlg.returnValue !== "save") return;
    try {
      await api("PUT", "/api/app/settings", collectSettings(cfg, pages, f));
      if (app.open && !$("logView").hidden) location.reload(); else showStart();
    } catch (e) { setStatus(e.message); $("startStatus").textContent = e.message; }
  };
}

// ---------- log chooser ----------

async function refreshApp() { Object.assign(app, await api("GET", "/api/app")); }

function show(view) {
  $("startView").hidden = view !== "start";
  $("logView").hidden = view !== "log";
}

async function showStart() {
  await refreshApp();
  show("start");
  setTitle("OpenLog");
  $("backToLog").hidden = !app.open;
  $("dataError").hidden = !app.data_error;
  if (app.data_error) {
    $("dataError").textContent = app.data_error;
  }
  $("appVersion").textContent = app.version || "";
  if (!state.updateAsked) { state.updateAsked = true; checkUpdate(false); }
  loadCalendar();
  const ul = $("recent");
  ul.innerHTML = app.recent.length ? "" : '<li class="subtle">No recent logs</li>';
  for (const p of app.recent) {
    const li = document.createElement("li");
    li.innerHTML = `<button class="link"><b>${esc(basename(p))}</b> <span class="subtle">${esc(dirname(p))}</span></button>`;
    li.firstChild.onclick = () => openLog(p);
    ul.appendChild(li);
  }
  if (!app.data_error && !state.contests) {
    state.contests = await api("GET", "/api/app/contests");
    filterContests();
  }
  $("contestSearch").focus();
}

// loadCalendar lists the coming contests from /api/app/calendar (when
// the contest_calendar setting is on). A contest OpenLog has a
// definition for picks it in the New log form; the others, and the
// "rules" link, open the calendar's page.
async function loadCalendar() {
  const panel = $("calendarPanel"), ul = $("calendar");
  let c;
  try {
    c = await api("GET", "/api/app/calendar");
  } catch (e) {
    c = { enabled: true, entries: [], error: e.message };
  }
  panel.hidden = !c.enabled;
  if (!c.enabled) return;
  const page = (link) => /^https?:\/\//.test(link) ? link : "";
  const day = (iso) => new Date(iso).toLocaleString("en-GB", { timeZone: "UTC", weekday: "short", day: "2-digit", month: "short", hour: "2-digit", minute: "2-digit", hour12: false }).replace(",", "").replace(/(\d\d):(\d\d)$/, "$1$2Z");
  ul.innerHTML = "";
  if (!c.entries.length) {
    ul.innerHTML = `<li class="subtle">${c.error ? "The contest calendar could not be read: " + esc(c.error) : "No contests in the calendar for the coming days."}</li>`;
    return;
  }
  for (const e of c.entries) {
    const li = document.createElement("li");
    if (e.running) li.className = "running";
    const end = new Date(e.end).toLocaleString("en-GB", { timeZone: "UTC", weekday: "short", hour: "2-digit", minute: "2-digit", hour12: false }).replace(",", "").replace(/(\d\d):(\d\d)$/, "$1$2Z");
    const when = e.running ? "On now until " + end : day(e.start);
    const link = page(e.link);
    li.innerHTML = `<button class="link" title="${e.contest ? "Start a log for this contest" : "Open the calendar's page"}">` +
      `<span class="when">${esc(when)}</span> · ${e.hours} h · <b>${esc(e.title)}</b></button>` +
      (link ? `<a href="${esc(link)}" target="_blank" rel="noopener">details</a>` : "");
    li.firstChild.onclick = () => {
      if (e.contest) pickContest(e.contest);
      else if (link) window.open(link, "_blank", "noopener");
    };
    ul.appendChild(li);
  }
}

// pickContest starts a log for a calendar contest.
function pickContest(id) { startNewLog(id); }

// checkUpdate asks /api/app/update whether a newer OpenLog is out: at
// start when the check_updates setting is on (failures stay silent), and
// on Check for updates (force), which also says when there is none.
async function checkUpdate(force) {
  const note = $("updateNote");
  let u;
  try {
    u = await api("GET", "/api/app/update" + (force ? "?force=1" : ""));
  } catch (e) {
    u = { error: e.message };
  }
  if (u.newer) {
    note.innerHTML = `OpenLog ${esc(u.latest)} is available (this is ${esc(u.current)}). ` +
      `<a href="${esc(u.url)}" target="_blank" rel="noopener">Download…</a>`;
  } else if (!force) {
    return;
  } else if (u.error) {
    note.textContent = "Could not check for updates: " + u.error;
  } else {
    note.textContent = `OpenLog ${u.current} is the latest version.`;
  }
  note.hidden = false;
}

// filterContests lists the contests matching every word of the search;
// a click (or Enter in the search, for the highlighted one) starts a log.
function filterContests() {
  const q = $("contestSearch").value.trim().toLowerCase();
  const words = q.split(/\s+/).filter(Boolean);
  state.shownContests = (state.contests || []).filter((c) => words.every((w) => (c.id + " " + c.name).toLowerCase().includes(w)));
  state.contestPick = 0;
  const ul = $("contestList");
  ul.innerHTML = "";
  for (const c of state.shownContests) {
    const li = document.createElement("li");
    li.innerHTML = `<button class="link">${esc(c.name)} <span class="subtle">— ${esc(c.id)}</span></button>`;
    li.firstChild.onclick = () => startNewLog(c.id);
    ul.appendChild(li);
  }
  markContestPick();
}

function markContestPick() {
  [...$("contestList").children].forEach((li, i) => li.classList.toggle("active", i === state.contestPick));
}

// startNewLog opens the station dialog for a new log of the contest:
// the callsign of the last log when none is typed, the contest category
// unless it is a general log, and the proposed file.
function startNewLog(id) {
  const c = (state.contests || []).find((x) => x.id === id);
  if (!c) return;
  state.newContest = id;
  $("newTitle").textContent = "New log: " + c.name;
  for (const el of document.querySelectorAll("#newForm .contest-only")) el.hidden = !!c.general;
  const f = $("newForm");
  if (!f.elements.Call.value && app.last_call) f.elements.Call.value = app.last_call;
  const inp = $("newPath");
  inp.value = ""; inp.dataset.chosen = "";
  inp.placeholder = `${app.log_dir || "."}/${id}-${new Date().getUTCFullYear()}.opl`;
  $("newStatus").textContent = "";
  $("newDlg").showModal();
  f.elements.Call.focus();
}

async function openLog(path) {
  try {
    await api("POST", "/api/app/open", { path });
    location.reload();
  } catch (e) { $("startStatus").textContent = e.message; }
}

function setupStart() {
  $("contestSearch").oninput = filterContests;
  $("contestSearch").onkeydown = (ev) => {
    const n = (state.shownContests || []).length;
    if (ev.key === "ArrowDown") { ev.preventDefault(); state.contestPick = Math.min(state.contestPick + 1, n - 1); markContestPick(); }
    if (ev.key === "ArrowUp") { ev.preventDefault(); state.contestPick = Math.max(state.contestPick - 1, 0); markContestPick(); }
    if (ev.key === "Enter" && n) { ev.preventDefault(); startNewLog(state.shownContests[state.contestPick].id); }
  };
  $("newCancel").onclick = () => { $("newDlg").close(); $("contestSearch").focus(); };
  $("backToLog").onclick = () => { show("log"); setTitle(state.contest.name + " — OpenLog"); $("call").focus(); };
  $("startSettings").onclick = openSettings;
  $("checkUpdates").onclick = () => checkUpdate(true);
  $("openForm").onsubmit = async (ev) => {
    ev.preventDefault();
    const path = $("openPath").value.trim();
    if (path) openLog(path); else $("openPath").focus();
  };
  $("newPath").oninput = () => { $("newPath").dataset.chosen = $("newPath").value ? "1" : ""; };
  $("newForm").onsubmit = async (ev) => {
    ev.preventDefault();
    const f = $("newForm");
    const station = {};
    for (const k of ["Call", "Operators", "Grid", "Exchange", "Category", "Power", "Assisted", "Band"]) station[k] = f.elements[k].value.trim().toUpperCase();
    try {
      await api("POST", "/api/app/new", { contest: state.newContest, path: $("newPath").value.trim(), station });
      location.reload();
    } catch (e) { $("newStatus").textContent = e.message; }
  };
}

// ---------- start ----------

async function boot() {
  setupStart();
  await refreshApp();
  if (!app.open) return showStart();
  show("log");
  await initLog();
}

// cwFrom is the first character of a CW line that shows when only fits
// characters fit, as in the desktop app: the start is cut so that the end
// shows, but never past the character being keyed.
function cwFrom(length, sent, fits) {
  return !(fits > 0) || length <= fits ? 0 : Math.min(length - fits, sent);
}

// cwCharWidth is the width of one character of the CW line (monospace).
let cwCharPx = 0;
function cwCharWidth(el) {
  if (!cwCharPx) {
    const ctx = document.createElement("canvas").getContext("2d");
    ctx.font = getComputedStyle(el).font;
    cwCharPx = ctx.measureText("M").width;
  }
  return cwCharPx || Infinity; // not measurable yet: nothing is cut
}

// showCW draws the CW line under the entry line, as the desktop does:
// the message being sent with its keyed characters coloured; a line too
// long loses its start (cwFrom); a finished one is blanked after a moment
// unless another follows.
let cwSeq = 0;
function showCW(c) {
  const seq = ++cwSeq;
  const el = $("cwSent");
  const text = [...(c.text || "")], sent = Math.min(Math.max(c.sent || 0, 0), text.length);
  // A line longer than its place loses its start, the rest drawn from the left edge.
  const from = cwFrom(text.length, sent, Math.floor(el.clientWidth / cwCharWidth(el)));
  el.innerHTML = text.length
    ? `<span class="sent">${esc(text.slice(from, sent).join(""))}</span>${esc(text.slice(Math.max(from, sent)).join(""))}` : "&nbsp;";
  if (text.length && sent === text.length) setTimeout(() => { if (seq === cwSeq) showCW({ text: "", sent: 0 }); }, 1500);
}

async function initLog() {
  const s = await api("GET", "/api/state");
  state.contest = s.contest; state.fields = s.fields || []; state.running = s.running;
  setTitle(s.contest.name + " — OpenLog");
  $("contest").textContent = s.contest.name;
  $("mycall").textContent = s.station.Call;
  $("logname").textContent = s.log;
  $("operator").value = s.operator || s.station.Call;
  $("fields").innerHTML = state.fields.map((f) =>
    `<label>${esc(f.label)}<input id="f_${esc(f.name)}"${f.note ? ' class="note"' : ""} ${f.max_length ? `maxlength="${f.max_length}"` : ""}></label>`).join("");
  $("mode").innerHTML = (s.contest.modes || ["CW", "SSB"]).map((m) => `<option>${esc(m)}</option>`).join("");
  if (s.freq) $("freq").value = s.freq.toFixed(1); // without a radio the band comes from here
  $("bmBand").innerHTML = '<option value="">radio</option>' + (s.contest.bands || []).map((b) => `<option>${esc(b)}</option>`).join("");
  $("bmBand").onchange = () => { state.bmBand = $("bmBand").value; refreshBandmap(); };
  onMenu($("bandmap").closest("section"), bandmapMenu);
  onMenu($("mults").closest("section"), multsMenu);
  onMenu($("cluster").closest("section"), clusterMenu);
  onMenu($("network").closest("section"), networkMenu);
  onMenu($("worldmap").closest("section"), worldMapMenu);
  api("GET", "/api/app/bandmap").then((o) => { state.bmSort = o.sort; refreshBandmap(); }, () => {});
  $("cwSent").hidden = !s.show_cw; // a keyer that tells what it has sent (not CAT), setting on
  showCW({ text: "", sent: 0 });
  $("opmode").textContent = state.running ? "RUN" : "S&P";
  $("opmode").onclick = () => setRunning(!state.running);
  $("call").addEventListener("input", () => {
    if (!$("call").value) { state.exchSent = false; state.sent = null; }
    clearTimeout(state.checkTimer); state.checkTimer = setTimeout(check, 150);
  });
  $("rescore").onclick = () => api("POST", "/api/rescore");
  $("stationBtn").onclick = openStation;
  $("msgBtn").onclick = openMessages;
  $("operator").onchange = () => api("POST", "/api/operator", { call: $("operator").value });
  $("clusterForm").onsubmit = (e) => { e.preventDefault(); api("POST", "/api/cluster/connect", { node: $("clusterNode").value }).then(() => setStatus("cluster connected"), (x) => setStatus(x.message)); };
  $("clusterCmd").onsubmit = (e) => { e.preventDefault(); api("POST", "/api/cluster/send", { line: $("clusterLine").value }).catch((x) => setStatus(x.message)); $("clusterLine").value = ""; };
  $("talkForm").onsubmit = (e) => { e.preventDefault(); api("POST", "/api/network/text", { text: $("talk").value }).catch((x) => setStatus(x.message)); $("talk").value = ""; };
  $("importFile").onchange = async () => {
    const f = $("importFile").files[0];
    if (!f) return;
    const fmt = /\.(log|cbr)$/i.test(f.name) ? "cabrillo" : "adif";
    const res = await fetch("/api/import?format=" + fmt, { method: "POST", body: await f.text() }).then((r) => r.json());
    $("importFile").value = "";
    setStatus(res.error || importMessage(res));
  };
  $("importBtn").onclick = importLog;
  $("exportSel").onchange = () => { const fmt = $("exportSel").value; $("exportSel").value = ""; if (fmt) exportLog(fmt); };
  $("settingsBtn").onclick = openSettings;
  $("logsBtn").onclick = showStart;
  $("closeLog").onclick = () => api("POST", "/api/app/close").then(() => location.reload(), (x) => setStatus(x.message));
  if (s.contest.rules || s.contest.web) {
    $("rulesBtn").hidden = false;
    $("rulesBtn").onclick = () => window.open(s.contest.rules || s.contest.web, "_blank", "noopener");
  }
  setInterval(() => { $("clock").textContent = new Date().toISOString().slice(11, 19) + "Z"; if (Date.now() % 5000 < 1000) { refreshBandChange(); refreshContestClock(); } else { showBandChange(); showContestClock(); } }, 1000);
  setInterval(() => { refreshRate(); refreshBandmap(); }, 30000);
  setInterval(refreshWorldMap, 60000); // the gray line moves
  refreshSolar();
  setInterval(refreshSolar, 600000);
  $("recStart").onclick = () => recorderAction("start");
  $("recStop").onclick = () => recorderAction("stop");
  onMenu($("recorderPanel"), () => [
    ["Start recording", () => recorderAction("start"), { disabled: recorder.recording }],
    ["Stop recording", () => recorderAction("stop"), { disabled: !recorder.recording }],
    "-", ["Recorder settings…", () => openSettings("Recorder")]]);
  refreshRecorder();
  setInterval(tickRecorder, 1000);
  setupWorldMap();
  renderFKeys();
  refreshAll();
  connectEvents();
}

boot().catch((e) => { setStatus(e.message); $("startStatus").textContent = e.message; });
