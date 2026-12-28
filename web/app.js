"use strict";

const LABEL = { "free": "Free", "maybe taken": "Maybe taken", "taken": "Taken" };

const search = document.getElementById("q");
const menus = ["lang", "size", "days"].map(id => document.getElementById(id));
const checks = ["unclaimed", "good", "taken"].map(id => document.getElementById(id));
const message = document.getElementById("message");
const list = document.getElementById("issues");
const more = document.getElementById("more");

let page = 1;          // the page shown last
let total = 0;         // how many issues match
let shown = new Set(); // their addresses, because the list can move between pages
let request = null;    // the newest request, so that older answers can be dropped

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

function row(issue) {
  const project = issue.project;
  const reason = issue.reason[0].toUpperCase() + issue.reason.slice(1);
  const language = project.language ? ` (${project.language})` : "";
  return el("li", { className: "issue " + issue.status.split(" ")[0] },
    link("title", issue.url, issue.title),
    el("p", {}, el("span", { className: "status", textContent: LABEL[issue.status] }), `. ${reason}.`),
    el("p", {}, link("", "https://github.com/" + project.name, project.name), `${language}, ${replyTime(project)}`));
}

function showUpdated(issues) {
  if (!issues.length) return;
  const newest = Math.max(...issues.map(i => Date.parse(i.checked_at)));
  const hours = Math.round((Date.now() - newest) / 3600000);
  document.getElementById("updated").textContent =
    hours < 1 ? "Updated less than an hour ago." : `Updated ${plural(hours, "hour")} ago.`;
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
    for (const menu of menus) query.set(menu.id, menu.value);
    for (const check of checks) query.set(check.id, check.checked);
    const answer = await fetch("/api/issues?" + query, { signal: mine.signal });
    if (!answer.ok) throw new Error("status " + answer.status);
    const result = await answer.json();
    if (mine !== request) return;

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

    message.textContent = total ? `${plural(total, "issue")}, best first` : "No issues match. Try fewer words or filters.";
    more.textContent = "Show more";
    more.hidden = !result.has_more;
    // Keyboard users carry on at the first new issue.
    if (wanted > 1) rows[0]?.querySelector("a").focus();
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
for (const filter of [...menus, ...checks]) filter.addEventListener("change", () => load(1));
more.addEventListener("click", () => load(page + 1));
document.getElementById("filters").addEventListener("submit", event => {
  event.preventDefault();
  clearTimeout(typing);
  load(1);
});

load(1);
