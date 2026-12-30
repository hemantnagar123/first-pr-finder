"use strict";

const LABEL = { "free": "Free", "maybe taken": "Maybe taken", "taken": "Taken" };

const search = document.getElementById("q");
const languages = [...document.querySelectorAll("[name=lang]")];
const menus = ["size", "days", "event"].map(id => document.getElementById(id));
const checks = ["unclaimed", "good", "taken"].map(id => document.getElementById(id));
const moreFilters = document.getElementById("more-filters");
const message = document.getElementById("message");
const list = document.getElementById("issues");
const more = document.getElementById("more");
const eventMenu = document.getElementById("event");

let page = 1;          // the page shown last
let total = 0;         // how many issues match
let shown = new Set(); // their addresses, because the list can move between pages
let request = null;    // the newest request, so that older answers can be dropped
let landing = location.pathname !== "/"; // on a page such as /go, with its own heading

// Builds an element. Text always goes in as plain text, so a stranger's issue
// title can never run as code.
function el(tag, props = {}, ...children) {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children);
  return node;
}

// Links only to GitHub, whatever the data says.
function link(className, address, text) {
  const safe = address.startsWith("https://github.com/");
  return el("a", { className, textContent: text, target: "_blank", rel: "noopener",
    ...(safe && { href: address }) });
}

function plural(n, word) {
  return n === 1 ? `1 ${word}` : `${n.toLocaleString("en")} ${word}s`;
}

function replyTime(project) {
  if (project.rating === "not enough data") return "too few pull requests to judge its replies";
  const bot = project.bot_first ? "a bot replies first, " : "";
  if (project.reply_hours === null) return bot + "the team often does not answer newcomers";
  const hours = Math.max(1, Math.round(project.reply_hours));
  return bot + "the team usually answers within " + (hours < 48 ? plural(hours, "hour") : plural(Math.round(hours / 24), "day"));
}

// With only a few pull requests, a percentage would say more than we know.
function mergeRate(project) {
  if (project.rating === "not enough data" || project.merged_percent === null) return "";
  return ` It merges ${project.merged_percent}% of newcomers' pull requests.`;
}

// Labels that nearly every issue here has, or that only help the maintainers.
const DULL_LABEL = /first.?(time|issue|bug|pr)|beginner|newcomer|starter|help.?wanted|grabs|hacktoberfest|contributions?.welcome|triage|priority|\bprio\b|^p\d$|stale|lifecycle|status|backlog|needs|accepted|approved/i;

// Google names only organisations, so not every project of one had a student.
function eventLabels(project) {
  return [["GSoC organisation", project.gsoc_years], ["LFX", project.lfx_years]]
    .filter(([, years]) => years?.length)
    .map(([name, years]) => `${name} ${yearText(years)}`);
}

// Turns 2022, 2024, 2025, 2026 into "2022, 2024–2026".
function yearText(years) {
  const groups = [];
  for (const year of years) {
    const last = groups.at(-1);
    if (last && year === last.at(-1) + 1) last.push(year); else groups.push([year]);
  }
  return groups.map(g => g.length > 2 ? `${g[0]}–${g.at(-1)}` : g.join(", ")).join(", ");
}

function labels(issue) {
  const useful = issue.labels.filter(name =>
    !DULL_LABEL.test(name) && name.toLowerCase() !== issue.project.language?.toLowerCase()).slice(0, 3);
  const events = eventLabels(issue.project);
  return useful.length || events.length ? [el("ul", { className: "labels", ariaLabel: "Labels" },
    ...events.map(name => el("li", { className: "event", textContent: name })),
    ...useful.map(name => el("li", { textContent: name })))] : [];
}

function row(issue) {
  const project = issue.project;
  const reason = issue.reason[0].toUpperCase() + issue.reason.slice(1);
  const language = project.language ? ` (${project.language})` : "";
  return el("li", { className: "issue " + issue.status.split(" ")[0] },
    link("title", issue.url, issue.title),
    el("p", {}, el("span", { className: "status", textContent: LABEL[issue.status] }), `. ${reason}.`),
    el("p", {}, link("", "https://github.com/" + project.name, project.name), `${language}, ${replyTime(project)}.${mergeRate(project)}`),
    ...labels(issue),
    ...(project.can_ask ? askBox(project) : []));
}

const NO_ANSWER = {
  "not found": "I couldn't find this in the docs we read.",
  "your limit": "You have used your AI answers for today.",
  "network limit": "Your network has used its AI answers for today.",
  "site limit": "Today's AI answers are used up.",
  "unavailable": "The AI can't answer right now.",
};

// A box to ask about a project's docs. It opens under the issue.
function askBox(project) {
  const id = "ask-" + Math.random().toString(36).slice(2);
  const open = el("button", { type: "button", className: "ask", textContent: "Ask about this project's docs" });
  const input = el("input", { type: "text", id, maxLength: 300, autocomplete: "off", required: true });
  const send = el("button", { textContent: "Ask" });
  const left = el("p", { className: "left" });
  const answer = el("div", { className: "answer", role: "status" });
  const form = el("form", { hidden: true },
    el("label", { htmlFor: id, textContent: `Question about the docs of ${project.name}` }),
    el("div", { className: "line" }, input, send), left, answer,
    el("p", { textContent: "An AI writes the answers from the project's docs. It can be wrong, so check the links." }));
  open.setAttribute("aria-expanded", "false");

  open.addEventListener("click", async () => {
    form.hidden = !form.hidden;
    open.setAttribute("aria-expanded", String(!form.hidden));
    if (form.hidden) return;
    input.focus();
    try {
      const reply = await fetch("/api/answers-left");
      if (reply.ok) left.textContent = leftText(await reply.json());
    } catch { /* the number is only extra information */ }
  });

  form.addEventListener("submit", async event => {
    event.preventDefault();
    const question = input.value.trim();
    if (!question || send.disabled) return;
    send.disabled = true;
    answer.replaceChildren(el("p", { textContent: "Reading the docs…" }));
    try {
      const reply = await fetch("/api/questions", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ project: project.name, question }),
      });
      if (!reply.ok) throw new Error("status " + reply.status);
      const result = await reply.json();
      left.textContent = leftText(result.left);
      answer.replaceChildren(...showAnswer(result));
    } catch {
      answer.replaceChildren(el("p", { textContent: "Could not get an answer. Try again." }));
    } finally {
      send.disabled = false;
    }
  });
  return [open, form];
}

function leftText(left) {
  const time = new Date(left.resets).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  return `You have ${left.you} of ${left.you_of} AI answers left today. The whole site has ${left.site} of ${left.site_of}. Resets at ${time}.`;
}

function showAnswer(result) {
  const sources = el("ol", {}, ...result.sources.map(s => el("li", {}, link("", s.url, s.heading))));
  if (result.status !== "answered") {
    const closest = result.sources.length ? " These parts are the closest:" : "";
    return [el("p", { textContent: NO_ANSWER[result.status] + closest }), sources];
  }
  const text = el("p", { className: "text" });
  for (const part of result.answer) {
    if (part.source) {
      const source = link("", result.sources[part.source - 1].url, `[${part.source}]`);
      source.title = result.sources[part.source - 1].heading;
      text.append(source);
    } else if (part.code) {
      text.append(el("code", { textContent: part.text }));
      if (part.unchecked) text.append(el("span", { className: "unchecked",
        textContent: " (Not word for word in the docs. Check it before you run it.)" }));
    } else {
      text.append(part.text);
    }
  }
  return [text, sources];
}

function showUpdated(issues) {
  if (!issues.length) return;
  const newest = Math.max(...issues.map(i => Date.parse(i.checked_at)));
  const hours = Math.round((Date.now() - newest) / 3600000);
  document.getElementById("updated").textContent =
    hours < 1 ? "Updated less than an hour ago." : `Updated ${plural(hours, "hour")} ago.`;
}

// The languages that are switched on. None means all of them.
function chosen() {
  return languages.filter(box => box.checked).map(box => box.value);
}

function inLanguages() {
  const names = chosen();
  return names.length ? new Intl.ListFormat("en", { type: "disjunction" }).format(names) : "all languages";
}

// Remembers the languages for the next visit. A browser may forbid that.
function rememberLanguages() {
  try { localStorage.setItem("languages", JSON.stringify(chosen())); } catch { /* choose again next time */ }
}

function recallLanguages() {
  try {
    const names = JSON.parse(localStorage.getItem("languages")) ?? [];
    for (const box of languages) box.checked = names.includes(box.value);
  } catch { /* start with all of them */ }
}

// The heading of a page such as /go is wrong once another language or event is
// chosen, so from then on this is the main page.
function leaveLanding() {
  const same = languages.every(box => box.checked === box.defaultChecked)
    && eventMenu.value === (eventMenu.querySelector("[selected]")?.value ?? "");
  if (!landing || same) return;
  landing = false;
  history.replaceState(null, "", "/");
  document.title = document.body.dataset.title;
  document.querySelector("h1").textContent = document.body.dataset.heading;
  document.getElementById("note")?.remove();
  rememberLanguages();
}

// Says how many of the folded filters are on, so that none is forgotten.
function countFilters() {
  const on = menus.filter(menu => menu.value).length + checks.filter(check => check.checked).length;
  moreFilters.textContent = on ? `More filters (${on} on)` : "More filters";
}

// Shows one page of issues.
function show(result, wanted) {
  if (wanted === 1) {
    shown = new Set();
    total = result.total;
    list.replaceChildren();
    showUpdated(result.issues);
  }
  page = wanted;
  const fresh = result.issues.filter(i => !shown.has(i.url));
  fresh.forEach(i => shown.add(i.url));
  const rows = fresh.map(row);
  list.append(...rows);

  message.textContent = total ? `${plural(total, "issue")} in ${inLanguages()}, best first` : "No issues match. Try fewer words or filters.";
  more.textContent = "Show more";
  more.hidden = !result.has_more;
  // Keyboard users carry on at the first new issue.
  if (wanted > 1) rows[0]?.querySelector("a").focus();
}

// Loads one page. Page 1 replaces the list, and later pages add to it.
async function load(wanted) {
  request?.abort();
  const mine = request = new AbortController();
  more.disabled = true;
  // Say "Loading" only if it takes a moment, so that fast answers do not flicker.
  const slow = setTimeout(() => { message.textContent = "Loading issues…"; }, 300);

  try {
    const query = new URLSearchParams({ q: search.value.trim(), page: wanted });
    for (const name of chosen()) query.append("lang", name);
    for (const menu of menus) query.set(menu.id, menu.value);
    for (const check of checks) query.set(check.id, check.checked);
    const answer = await fetch("/api/issues?" + query, { signal: mine.signal });
    if (!answer.ok) throw new Error("status " + answer.status);
    const result = await answer.json();
    if (mine !== request) return;

    show(result, wanted);
  } catch (error) {
    if (mine !== request) return; // a newer request took over
    if (wanted === 1) {
      list.replaceChildren();
      page = 0; // so that the button loads page 1
    }
    message.textContent = "Could not load the issues.";
    more.textContent = "Try again";
    more.hidden = false;
  } finally {
    clearTimeout(slow);
    if (mine === request) more.disabled = false;
  }
}

let typing;
search.addEventListener("input", () => {
  clearTimeout(typing);
  typing = setTimeout(() => load(1), 250);
});
for (const box of languages) box.addEventListener("change", () => { rememberLanguages(); leaveLanding(); load(1); });
for (const filter of [...menus, ...checks]) filter.addEventListener("change", () => { countFilters(); leaveLanding(); load(1); });
more.addEventListener("click", () => load(page + 1));
document.getElementById("filters").addEventListener("submit", event => {
  event.preventDefault();
  clearTimeout(typing);
  load(1);
});

// A page such as /go brings its filters and its first issues along.
if (landing) document.getElementById("filters").reset(); else recallLanguages();
countFilters();
const first = document.getElementById("first");
if (first) show(JSON.parse(first.textContent), 1); else load(1);
