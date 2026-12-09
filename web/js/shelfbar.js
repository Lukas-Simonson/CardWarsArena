// The controls above the deck shelf: always there, with the search in view and the filters and sort order folded away
// until asked for. They only draw and report; what they mean (matching, ordering, favorites) is in decklist.js, and
// main.js keeps the state.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { landscapeName } from "./describe.js";
import { diamondColour, isFiltering, activeFilters, SORTS, sortOf } from "./decklist.js";

const chip = (label, pressed, onclick, dot) =>
  h("button", { type: "button", class: "chip", "aria-pressed": pressed ? "true" : "false", onclick, title: dot ? label : null },
    dot && h("i", { class: "dot", "aria-hidden": "true", style: `background:${diamondColour(dot)}` }), h("span", { class: dot ? "lbl" : "" }, label)); // a Landscape's name gives way to its diamond on a narrow screen

/**
 * @param {{boxes:object, prefs:object, view:object, choices:{heroes:object[], lands:string[]}, count:number, open:boolean, on:object}} m
 *   on: { onView(patch), onClear(), onSort(value), onHideStarters(bool), onToggle(open) }
 * `search` is kept between draws (the caller passes the same element back) so typing is not interrupted.
 */
export function shelfBar({ boxes, prefs, view, choices, count, open, on }, search) {
  const input = search ?? h("input", { type: "search", class: "well", autocomplete: "off", placeholder: t("shelf.search"), "aria-label": t("shelf.search") });
  input.oninput = () => on.onView({ query: input.value });
  if (input.value !== view.query) input.value = view.query;

  const n = activeFilters(view, prefs);
  const toggle = h("button", { type: "button", class: "chip filtertoggle", "aria-expanded": open ? "true" : "false", "aria-controls": "shelfpanel", onclick: () => on.onToggle(!open) },
    h("span", { class: "caret", "aria-hidden": "true" }, open ? "▾" : "▸"), t("shelf.filters"), n > 0 && h("b", { class: "badge", "aria-label": t("shelf.filters_on", { n }) }, n));

  const kinds = [["all", "shelf.kind_all"], ["starter", "shelf.kind_starter"], ...(boxes.mine.length ? [["mine", "shelf.kind_mine"]] : [])];
  const hero = h("select", { class: "well", "aria-label": t("shelf.hero"), onchange: () => on.onView({ hero: hero.value }) },
    h("option", { value: "" }, t("shelf.hero_any")), choices.heroes.map((o) => h("option", { value: o.value }, o.name)));
  hero.value = view.hero;
  const sort = h("select", { class: "well", "aria-label": t("shelf.sort"), onchange: () => on.onSort(sort.value) },
    SORTS.map((s) => h("option", { value: s }, t(`shelf.sort_${s}`))));
  sort.value = sortOf(prefs, boxes);

  return h("div", { class: "shelfbar", role: "search", "aria-label": t("shelf.bar") },
    h("div", { class: "shelfrow" }, input, toggle),
    h("div", { class: "shelfpanel", id: "shelfpanel", hidden: !open },
      h("div", { class: "shelfrow" }, hero, sort),
      h("div", { class: "shelfrow" },
        h("div", { class: "chips", role: "group", "aria-label": t("shelf.kind") }, kinds.map(([k, key]) => chip(t(key), view.kind === k, () => on.onView({ kind: k })))),
        h("div", { class: "chips", role: "group", "aria-label": t("shelf.land") }, choices.lands.map((l) => chip(landscapeName(l), view.land === l, () => on.onView({ land: view.land === l ? "" : l }), l))),
        boxes.mine.some((b) => b.disabled) && chip(t("shelf.playable"), view.playable, () => on.onView({ playable: !view.playable })),
        boxes.mine.some((b) => !b.disabled) && chip(t("shelf.hide_starters"), prefs.hide_starters, () => on.onHideStarters(!prefs.hide_starters)))),
    h("div", { class: "shelfrow" },
      h("span", { class: "shelfcount", role: "status" }, t("shelf.count", { n: count })),
      isFiltering(view) && h("button", { type: "button", class: "btn-steel", onclick: on.onClear }, t("shelf.clear"))));
}
