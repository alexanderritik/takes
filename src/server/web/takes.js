// Shared by the pages: talking to the engine, building elements, and the
// pieces every page draws. The pages only show what the engine says.
const P = window.takesPretty;
const secs = P.secs;

async function api(path, options) {
  const res = await fetch("/takes/api/" + path, options);
  const body = await res.json().catch(() => ({ error: { message: res.statusText } }));
  if (!res.ok) {
    const err = new Error((body.error && body.error.message) || res.statusText);
    err.code = body.error && body.error.code;
    err.conflicts = (body.error && body.error.conflicts) || [];
    throw err;
  }
  return body;
}

// Requests that change something carry a header, which the server insists on.
function post(path, body) {
  return api(path, {
    method: "POST",
    headers: { "X-Takes": "1", "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
}

// el("div", {class: "x", onclick: f}, child, "text", ...) builds an element.
function el(tag, attrs, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(attrs || {})) {
    if (key.startsWith("on")) node.addEventListener(key.slice(2), value);
    else if (value !== false && value != null) node.setAttribute(key, value === true ? "" : value);
  }
  node.append(...kids(children));
  return node;
}

// kids flattens a list of children and drops the ones a condition left out,
// so callers can write `condition && el(...)`.
function kids(...children) {
  return children.flat(Infinity).filter((child) => child != null && child !== false);
}

function ago(time) {
  const s = (Date.now() - new Date(time)) / 1000;
  if (s < 60) return "just now";
  if (s < 3600) return Math.floor(s / 60) + " min ago";
  if (s < 86400) return Math.floor(s / 3600) + " h ago";
  return new Date(time).toLocaleDateString();
}

const remember = {
  get: (key) => { try { return localStorage.getItem(key) || ""; } catch { return ""; } },
  set: (key, value) => { try { localStorage.setItem(key, value); } catch { /* private window */ } },
};

// nav draws the top bar. active names the current page.
function nav(active) {
  const link = (href, text, name) =>
    el("a", { href, class: "btn btn-ghost btn-sm" + (name === active ? " btn-active" : "") }, text);
  document.getElementById("nav").replaceChildren(
    el("div", { class: "navbar bg-base-100 border-b border-base-300 px-4 sticky top-0 z-20" },
      el("div", { class: "flex-1 gap-3 items-center" },
        el("a", { href: "/takes/", class: "text-lg font-bold tracking-tight" }, "takes"),
        el("span", { class: "badge badge-ghost", id: "project", hidden: true })),
      el("div", { class: "flex-none gap-1" },
        link("/takes/", "Overview", "overview"),
        link("/takes/library", "Library", "library"),
        link("/takes/guide", "Guide", "guide"))));
}

function setProject(name) {
  const badge = document.getElementById("project");
  badge.textContent = name;
  badge.hidden = false;
}

const who = (author) => ({ import: "Import", owner: "Owner" }[author] || author);

// avatar is a small circle with the author's initial.
function avatar(name) {
  const colors = ["bg-primary text-primary-content", "bg-secondary text-secondary-content",
    "bg-accent text-accent-content", "bg-neutral text-neutral-content", "bg-info text-info-content"];
  let n = 0;
  for (const ch of name) n = (n * 31 + ch.charCodeAt(0)) % colors.length;
  return el("div", { class: "avatar placeholder shrink-0", title: who(name) },
    el("div", { class: "w-8 rounded-full " + colors[n] },
      el("span", { class: "text-xs font-semibold" }, who(name).slice(0, 1).toUpperCase())));
}

// strip draws a timeline: one block per clip, as wide as the clip is long.
// marks says which clips to point out: {id: "added" | "changed" | "removed"}.
// With onClip, each clip is a button.
function strip(clips, marks = {}, onClip) {
  const row = el("div", { class: "strip" });
  for (const c of clips) {
    const mark = marks[c.id];
    const attrs = {
      class: "clip" + (mark ? " " + mark : ""),
      style: `flex: ${Math.max(c.out - c.in, 1)} 1 0`,
      title: `${P.nice(c.id)} · ${c.src}, ${secs(c.in)} to ${secs(c.out)}`,
    };
    if (onClip) Object.assign(attrs, { type: "button", onclick: () => onClip(c) });
    row.append(el(onClip ? "button" : "div", attrs,
      mark && el("span", { class: "mark" }, mark),
      el("span", { class: "name" }, P.nice(c.id))));
  }
  return row;
}

function changeList(lines, kind = "") {
  return el("ul", { class: "changes " + kind }, lines.map((line) => el("li", {}, P.pretty(line))));
}

// modal opens a dialog with a title and content, and removes it when closed.
function modal(title, ...content) {
  const dialog = el("dialog", { class: "modal" },
    el("div", { class: "modal-box max-w-2xl" },
      el("form", { method: "dialog" },
        el("button", { class: "btn btn-sm btn-circle btn-ghost absolute right-2 top-2", "aria-label": "Close" }, "✕")),
      el("h3", { class: "font-semibold text-lg mb-3 pr-8" }, title),
      ...kids(content)),
    el("form", { method: "dialog", class: "modal-backdrop" }, el("button", {}, "close")));
  dialog.addEventListener("close", () => dialog.remove());
  document.body.append(dialog);
  dialog.showModal();
  return dialog;
}

// showClipHistory opens the story of one clip: who changed it, when, and how.
async function showClipHistory(ref, clip) {
  const body = el("div", {}, el("span", { class: "loading loading-dots loading-sm" }));
  modal(P.nice(clip.id),
    el("p", { class: "text-sm opacity-60 -mt-2 mb-4" }, `${clip.src}, ${secs(clip.in)} to ${secs(clip.out)}`),
    body);
  try {
    const story = await api(`clip?v=${encodeURIComponent(ref)}&id=${encodeURIComponent(clip.id)}`);
    body.replaceChildren(el("ol", { class: "grid gap-4" }, story.map((c) => {
      const m = P.message(c.message);
      return el("li", { class: "flex gap-3" },
        avatar(c.author),
        el("div", { class: "min-w-0 flex-1" },
          el("div", { class: "flex flex-wrap items-baseline gap-x-2" },
            el("span", { class: "font-medium" }, m.text),
            el("span", { class: "text-xs opacity-60" }, who(c.author) + " · " + ago(c.time))),
          changeList(c.what),
          c.via && el("div", { class: "text-xs opacity-60 mt-1" }, "Brought into this cut when its request was approved.")));
    })));
  } catch (err) {
    body.replaceChildren(el("div", { role: "alert", class: "alert alert-error text-sm" }, err.message));
  }
}

function showError(err) {
  document.querySelector("main").prepend(
    el("div", { role: "alert", class: "alert alert-error banner error" }, el("span", {}, String(err.message || err))));
}
