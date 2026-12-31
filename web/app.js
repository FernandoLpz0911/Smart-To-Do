"use strict";

const api = {
  token: localStorage.getItem("token") || "",
  tz: Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC",

  async call(method, path, body, extra) {
    const headers = { "Content-Type": "application/json" };
    if (this.token) headers["Authorization"] = "Bearer " + this.token;
    Object.assign(headers, extra || {});
    const res = await fetch(path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    let data = {};
    try { data = await res.json(); } catch (e) { /* empty body */ }
    return { ok: res.ok, status: res.status, data };
  },

  signup(email, password) {
    return this.call("POST", "/signup", { email, password, time_zone: this.tz });
  },
  login(email, password) {
    return this.call("POST", "/login", { email, password });
  },
  board() { return this.call("GET", "/tasks"); },
  add(text) {
    return this.call("POST", "/tasks", { text }, { "Idempotency-Key": crypto.randomUUID() });
  },
  patch(id, change) { return this.call("PATCH", "/tasks/" + id, change); },
  undo() { return this.call("POST", "/undo", {}); },
};

const el = (id) => document.getElementById(id);
let showingLater = false;
let topToday = null;

function errorText(data, fallback) {
  if (data && data.error && data.error.message) return data.error.message;
  return fallback;
}

function whenLabel(t) {
  const parts = [];
  if (t.repeat_id) parts.push("repeats");
  if (t.due_on) parts.push(t.due_on);
  if (t.due_time) parts.push(t.due_time);
  return parts.join(" ");
}

function taskRow(t, actions) {
  const li = document.createElement("li");
  li.className = "task";

  const title = document.createElement("span");
  title.className = "title";
  title.textContent = t.title;
  li.appendChild(title);

  const when = whenLabel(t);
  if (when) {
    const w = document.createElement("span");
    w.className = "when";
    w.textContent = when;
    li.appendChild(w);
  }

  const acts = document.createElement("span");
  acts.className = "acts";
  for (const a of actions) {
    const b = document.createElement("button");
    b.textContent = a.label;
    b.onclick = a.run;
    acts.appendChild(b);
  }
  li.appendChild(acts);
  return li;
}

async function refresh() {
  const r = await api.board();
  if (!r.ok) { return signOut(); }
  const b = r.data;

  topToday = b.today.length ? b.today[0] : null;

  const todayList = el("today-list");
  todayList.replaceChildren();
  for (const t of b.today) {
    todayList.appendChild(taskRow(t, [
      { label: "done", run: () => move(t.id, "done") },
      { label: "not now", run: () => move(t.id, "later") },
    ]));
  }

  const waiting = b.inbox.length + b.later.length;
  el("toggle-later").textContent = showingLater
    ? "hide what is waiting"
    : "Later (" + waiting + ")";
  el("inbox-wrap").hidden = !showingLater;

  const inboxList = el("inbox-list");
  inboxList.replaceChildren();
  for (const t of b.inbox) {
    inboxList.appendChild(taskRow(t, [
      { label: "today", run: () => move(t.id, "today") },
      { label: "a day", run: () => move(t.id, "later") },
      { label: "delete", run: () => move(t.id, "deleted") },
    ]));
  }

  const laterList = el("later-list");
  laterList.replaceChildren();
  el("later-head").hidden = b.later.length === 0;
  for (const t of b.later) {
    laterList.appendChild(taskRow(t, [
      { label: "today", run: () => move(t.id, "today") },
      { label: "inbox", run: () => move(t.id, "inbox") },
      { label: "delete", run: () => move(t.id, "deleted") },
    ]));
  }
}

async function move(id, state) {
  const r = await api.patch(id, { state });
  if (!r.ok) {
    el("add-note").textContent = errorText(r.data, "could not move that task");
    return;
  }
  closeFocus();
  await refresh();
}

async function addTask(text) {
  if (!text.trim()) return;
  const r = await api.add(text);
  if (!r.ok) {
    el("add-note").textContent = errorText(r.data, "could not add that");
    return;
  }
  const when = whenLabel(r.data);
  el("add-note").textContent = when ? "added, read as: " + when : "added to your inbox";
  el("add-text").value = "";
  await refresh();
}

async function doUndo() {
  const r = await api.undo();
  if (!r.ok) {
    el("add-note").textContent = errorText(r.data, "nothing to undo");
    return;
  }
  el("add-note").textContent = "undone";
  await refresh();
}

function openFocus() {
  if (!topToday) return;
  el("focus-title").textContent = topToday.title;
  el("focus").hidden = false;
}
function closeFocus() { el("focus").hidden = true; }

function showBoard() {
  el("auth").hidden = true;
  el("board").hidden = false;
  refresh();
}
function showAuth() {
  el("board").hidden = true;
  el("auth").hidden = false;
  offerDemo();
}

// On the public demo, show a one-tap login with the shared account. The server
// resets it every night, so anything typed here is temporary.
async function offerDemo() {
  try {
    const res = await fetch("/demo");
    const info = await res.json();
    if (!info.enabled) return;
    el("demo-hint").hidden = false;
    el("demo-note").textContent = " \u2014 a shared account that resets nightly";
    el("demo-btn").onclick = async () => {
      const l = await api.login(info.email, info.password);
      if (!l.ok) { el("auth-msg").textContent = "The demo is resetting, try again in a moment."; return; }
      api.token = l.data.token;
      localStorage.setItem("token", api.token);
      showBoard();
    };
  } catch (_e) { /* no demo endpoint: leave the hint hidden */ }
}
function signOut() {
  api.token = "";
  localStorage.removeItem("token");
  showAuth();
}

function wire() {
  el("auth-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    await authenticate(false);
  });
  el("signup-btn").addEventListener("click", () => authenticate(true));
  el("sign-out").addEventListener("click", signOut);

  el("add-form").addEventListener("submit", (e) => {
    e.preventDefault();
    addTask(el("add-text").value);
  });
  el("undo").addEventListener("click", doUndo);
  el("toggle-later").addEventListener("click", () => {
    showingLater = !showingLater;
    refresh();
  });
  el("focus-done").addEventListener("click", () => topToday && move(topToday.id, "done"));
  el("focus-later").addEventListener("click", () => topToday && move(topToday.id, "later"));
  el("focus-close").addEventListener("click", closeFocus);

  document.addEventListener("keydown", (e) => {
    const typing = ["INPUT", "TEXTAREA"].includes(document.activeElement.tagName);
    if (el("board").hidden) return;
    if (e.key === "n" && !typing) { e.preventDefault(); el("add-text").focus(); }
    else if (e.key === "z" && !typing) { e.preventDefault(); doUndo(); }
    else if (e.key === "Enter" && !typing && topToday) { e.preventDefault(); move(topToday.id, "done"); }
  });
}

async function authenticate(isSignup) {
  const email = el("email").value;
  const password = el("password").value;
  const msg = el("auth-msg");
  if (isSignup) {
    const s = await api.signup(email, password);
    if (!s.ok) { msg.textContent = errorText(s.data, "could not sign up"); return; }
  }
  const l = await api.login(email, password);
  if (!l.ok) { msg.textContent = errorText(l.data, "wrong email or password"); return; }
  api.token = l.data.token;
  localStorage.setItem("token", api.token);
  msg.textContent = "";
  showBoard();
}

wire();
if (api.token) showBoard(); else showAuth();
