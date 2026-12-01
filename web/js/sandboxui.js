// The sandbox tools on the game screen (a room made from the /scenario page): undo, fork, export, and edits that change the
// game without the rules. It draws what state and ui hold and says what was asked through `on`; the messages are in
// server/docs/protocol.md ("Sandbox"), the pure parts (building an edit, reading a recording) in sandbox.js.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { problemText } from "./errors.js";
import { EDIT_KINDS, LANDSCAPES, editMessage, exportFileName } from "./sandbox.js";

/** What the edit form holds, and whether the tool tray is open: kept in `ui` so a re-render does not empty it. */
export const newSandboxUi = () => ({ open: false, kind: "give", at: "", error: "", f: { seat: "1", lane: "1", card: "", damage: "", hp: "", actions: "", landscape: LANDSCAPES[0], exhausted: false, face_down: false, frozen: false } });

/** Which fields each kind of edit asks for. */
const FIELDS = {
  give: ["seat", "card"],
  put_creature: ["seat", "lane", "card", "damage", "exhausted"],
  put_building: ["seat", "lane", "card", "exhausted"],
  set_hp: ["seat", "hp"],
  set_actions: ["actions"],
  set_landscape: ["seat", "lane", "landscape", "face_down", "frozen"],
};

const field = (id, label, input) => h("label", { class: "sbfield", for: id }, h("span", {}, label), input);

function control(name, ui, ctx) {
  const s = ui.sandbox, id = `sb-${name}`;
  const set = (value) => { s.f[name] = value; };
  const text = (attrs = {}) => h("input", { id, value: s.f[name], autocomplete: "off", spellcheck: "false", oninput: (e) => set(e.target.value), ...attrs });
  const check = () => h("input", { id, type: "checkbox", checked: s.f[name], onchange: (e) => set(e.target.checked) });
  const pick = (options) => h("select", { id, onchange: (e) => set(e.target.value) }, options.map(([value, label]) => h("option", { value, selected: String(s.f[name]) === String(value) }, label)));
  switch (name) {
    case "seat": return field(id, t("sandbox.seat"), pick([0, 1].map((i) => [String(i + 1), ctx.names?.[i] || t("sandbox.seat_n", { n: i + 1 })])));
    case "lane": return field(id, t("sandbox.lane"), pick([1, 2, 3, 4].map((n) => [String(n), String(n)])));
    case "card": return field(id, t("sandbox.card"), text({ list: "sbcards", placeholder: t("sandbox.card_hint") }));
    case "damage": return field(id, t("sandbox.damage"), text({ inputmode: "numeric", size: "4" }));
    case "hp": return field(id, t("sandbox.hp"), text({ inputmode: "numeric", size: "4" }));
    case "actions": return field(id, t("sandbox.actions"), text({ inputmode: "numeric", size: "4" }));
    case "landscape": return field(id, t("sandbox.landscape"), pick(LANDSCAPES.map((l) => [l, t(`landscape.${l}`)])));
    case "exhausted": return field(id, t("sandbox.exhausted"), check());
    case "face_down": return field(id, t("sandbox.face_down"), check());
    case "frozen": return field(id, t("sandbox.frozen"), check());
  }
  return null;
}

/**
 * The tray: a drawer under the top bar in a sandbox room. `state.steps` is how many actions and edits there are since the
 * scenario (what Undo can take back) and `state.warnings` what loading the scenario had to say.
 */
export function sandboxTray({ state, cards, ui }, on) {
  const s = ui.sandbox, steps = state.steps ?? 0;
  const ctx = { names: state.names };
  const button = (label, hint, onclick, disabled = false) => h("button", { type: "button", class: "btn-steel small", title: hint, disabled, onclick }, label);
  const atNumber = s.at === "" ? null : Number(s.at);
  const forkAt = atNumber !== null && Number.isInteger(atNumber) && atNumber >= 0 && atNumber <= steps ? atNumber : null;
  const apply = () => {
    const r = editMessage(s.kind, s.f);
    s.error = r.error ? t(r.error.key, r.error.params.field ? { ...r.error.params, field: t(`sandbox.f_${r.error.params.field}`) } : r.error.params) : "";
    if (r.edit) on.onEdit(r.edit);
    else on.onSandboxChange();
  };
  return h("details", { class: "well sandboxtray", open: s.open, ontoggle: (e) => { s.open = e.target.open; } },
    h("summary", {}, t("sandbox.tools"), " · ", t("sandbox.steps", { n: steps })),
    h("div", { class: "sbrow" },
      button(t("sandbox.undo"), t("sandbox.undo_hint"), on.onUndo, steps === 0),
      h("span", { class: "sbgroup" },
        button(t("sandbox.fork"), t("sandbox.fork_hint"), () => on.onFork(forkAt)),
        h("label", { class: "sbfield inline" }, h("span", {}, t("sandbox.fork_at")),
          h("input", { value: s.at, inputmode: "numeric", size: "4", placeholder: String(steps), "aria-label": t("sandbox.fork_at"), oninput: (e) => { s.at = e.target.value; } }))),
      button(t("sandbox.export_game"), t("sandbox.export_game_hint"), () => on.onExport("game")),
      button(t("sandbox.export_position"), t("sandbox.export_position_hint"), () => on.onExport("position"))),
    state.warnings?.length ? h("div", { class: "sbwarn" }, h("b", {}, t("sandbox.warnings")), h("ul", {}, state.warnings.map((p) => h("li", {}, problemText(p, cards))))) : null,
    h("form", { class: "sbedit", onsubmit: (e) => { e.preventDefault(); apply(); } },
      h("h3", {}, t("sandbox.edit")),
      h("p", { class: "muted" }, t("sandbox.edit_hint")),
      h("div", { class: "sbrow" },
        field("sb-kind", t("sandbox.kind"), h("select", { id: "sb-kind", onchange: (e) => { s.kind = e.target.value; s.error = ""; on.onSandboxChange(); } },
          EDIT_KINDS.map((k) => h("option", { value: k, selected: s.kind === k }, t(`sandbox.k_${k}`))))),
        ...FIELDS[s.kind].map((name) => control(name, ui, ctx)),
        h("button", { type: "submit", class: "btn-green small" }, t("sandbox.apply"))),
      s.error ? h("p", { class: "sberror", role: "alert" }, s.error) : null),
    h("datalist", { id: "sbcards" }, Object.values(cards ?? {}).map((c) => h("option", { value: c.name }))));
}

/**
 * A dialog showing something exported: the text to copy or download, any notes about what it could not say exactly, and,
 * for a fork, the link that opens it in a new tab (a click is what lets a browser open one).
 */
export function exportDialog({ title, text, notes = [], link = "", fileName, kind }) {
  const box = h("textarea", { class: "well decktext", readonly: true, rows: "12", spellcheck: "false", "aria-label": title });
  box.value = text;
  const copy = h("button", { type: "button", class: "btn-steel modalopt", onclick: async () => {
    try { await navigator.clipboard.writeText(text); copy.textContent = t("log.copied"); setTimeout(() => { if (copy.isConnected) copy.textContent = t("sandbox.copy"); }, 1500); } catch { box.select(); }
  } }, t("sandbox.copy"));
  const download = h("button", { type: "button", class: "btn-steel modalopt", onclick: () => {
    const url = URL.createObjectURL(new Blob([text], { type: "application/json;charset=utf-8" }));
    const a = h("a", { href: url, download: fileName ?? exportFileName(kind, "") });
    document.body.append(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  } }, t("sandbox.download"));
  const dlg = h("dialog", { class: "modal parch deckdialog", "aria-label": title },
    h("h2", {}, title),
    link ? h("p", {}, h("a", { href: link, target: "_blank", rel: "noopener", class: "btn-green sblink" }, t("sandbox.open_fork")), " ", t("sandbox.fork_hint_new_tab")) : h("p", {}, t("sandbox.export_text")),
    notes.length ? h("div", { class: "sbwarn dark" }, h("b", {}, t("sandbox.export_dropped")), h("ul", {}, notes.map((n) => h("li", {}, n)))) : null,
    box,
    h("div", { class: "modalrow" }, copy, download, h("button", { type: "button", class: "btn-steel modalopt", onclick: () => dlg.close() }, t("common.close"))));
  dlg.addEventListener("close", () => dlg.remove());
  dlg.addEventListener("click", (e) => { if (e.target === dlg) dlg.close(); });
  document.querySelectorAll("dialog.deckdialog").forEach((d) => d.remove());
  document.body.append(dlg);
  dlg.showModal();
  box.select();
}
