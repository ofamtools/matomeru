(() => {
  "use strict";

  const find = (selector, scope = document) => scope.querySelector(selector);
  const all = (selector, scope = document) => [...scope.querySelectorAll(selector)];
  const deckURL = document.body.dataset.deckUrl;
  const groups = new Map(all(".entry-group").map(group => [group.dataset.group, group]));
  const cards = () => all(".entry", find("#deck-groups"));
  const stateByCard = new WeakMap();
  const groupPills = all(".group-filters button");
  const emptyGroupPill = find("[data-empty-group]");
  const submitButton = find("#submit");
  const addButton = find("#add-entry");
  const submitTarget = find("#submit-target");
  const sort = find("#sort");
  const status = find("#status");
  const titleOrder = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

  let activeGroup = null;
  let nextOrder = 0;
  let busy = false;
  let awaitingRefresh = false;

  const searches = ["filter", "highlight"].map(id => ({
    input: document.getElementById(id),
    timer: null,
    controller: null,
    matches: null,
  }));
  const [filter, highlight] = searches;

  function selectedAction(card) {
    return find('[data-action][aria-pressed="true"]', card)?.dataset.action ?? "";
  }

  function field(card, name) {
    return find(`[data-field="${name}"]`, card);
  }

  function isDraft(card) {
    return !card.dataset.entryId;
  }

  function isPending(card) {
    const state = stateByCard.get(card);
    if (!isDraft(card) && !state.inflight && !Object.keys(state.changes).length) {
      return state.savedPending;
    }
    if (isDraft(card) && !field(card, "title").value.trim()) return false;
    return card.dataset.submitted !== "true" && Boolean(
      selectedAction(card) || field(card, "notes").value.trim() || card.dataset.ownerAdded === "true",
    );
  }

  function title(card) {
    return field(card, "title")?.value ?? find("h3", card).textContent;
  }

  function initialize(card, groupKey) {
    stateByCard.set(card, {
      changes: {},
      createID: null,
      timer: null,
      inflight: null,
      order: nextOrder++,
      savedPending: card.dataset.pending === "true",
    });
    card.dataset.entryGroup = groupKey;
    const select = field(card, "groupKey");
    if (select) {
      select.replaceChildren(find("#group-options").content.cloneNode(true));
      select.value = groupKey;
    }
  }

  function compareCards(left, right) {
    const byTitle = titleOrder.compare(title(left), title(right));
    const byDecision = Number(Boolean(selectedAction(left))) - Number(Boolean(selectedAction(right)));
    const kind = sort.value;
    const ordering = { title: byTitle, "title-desc": -byTitle, decision: byDecision };
    return (ordering[kind] ?? 0) || stateByCard.get(left).order - stateByCard.get(right).order;
  }

  function positionCards() {
    for (const card of cards()) {
      if (card.contains(document.activeElement)) continue;
      const group = groups.get(card.dataset.entryGroup);
      if (group && card.closest(".entry-group") !== group) find(".entry-list", group).append(card);
    }
    for (const group of groups.values()) {
      if (group.contains(document.activeElement)) continue;
      const list = find(".entry-list", group);
      const old = [...list.children];
      const sorted = [...old].sort(compareCards);
      if (sorted.some((card, index) => old[index] !== card)) list.append(...sorted);
    }
  }

  function displayCards() {
    positionCards();
    let visible = 0;
    for (const [key, group] of groups) {
      let shown = 0;
      for (const card of all(".entry", group)) {
        const matchesGroup = activeGroup === null || activeGroup === card.dataset.entryGroup;
        const matchesFilter = filter.matches === null || filter.matches.has(card.dataset.entryId);
        card.hidden = !isDraft(card) && !card.contains(document.activeElement) && !(matchesGroup && matchesFilter);
        card.dataset.match = String(highlight.matches?.has(card.dataset.entryId) ?? false);
        shown += Number(!card.hidden);
      }
      group.hidden = shown === 0;
      visible += shown;
    }
    if (emptyGroupPill) {
      emptyGroupPill.hidden = activeGroup !== "" && !find(".entry", groups.get(""));
    }
    const empty = find("#empty-view");
    empty.hidden = visible !== 0;
    empty.textContent = cards().length ? "No items match these filters." : "No items yet.";
  }

  function updateTotals() {
    let decided = 0;
    let total = 0;
    let pending = 0;
    for (const group of groups.values()) {
      let groupDecided = 0;
      let groupTotal = 0;
      for (const card of all(".entry", group)) {
        const entryPending = isPending(card);
        const named = !isDraft(card) || Boolean(field(card, "title").value.trim());
        groupTotal += Number(named);
        groupDecided += Number(named && Boolean(selectedAction(card)));
        pending += Number(entryPending);
        card.dataset.pending = String(entryPending);
      }
      find(".group-count", group).textContent = `${groupDecided} / ${groupTotal} decided`;
      decided += groupDecided;
      total += groupTotal;
    }
    find("#tally").textContent = `${decided} / ${total} decided`;
    submitButton.textContent = awaitingRefresh ? "Sync deck" : `Submit Answered (${pending})`;
    submitButton.disabled = busy || (!awaitingRefresh && pending === 0);
  }

  async function request(path, { method = "GET", body, signal } = {}) {
    const headers = { Accept: "application/json" };
    if (body !== undefined) headers["Content-Type"] = "application/json";
    const response = await fetch(deckURL + path, {
      method, headers, signal, cache: "no-store",
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const result = await response.json();
    if (!response.ok) throw new Error(result.error || `Request failed (${response.status})`);
    return result;
  }

  function searchEntries(search) {
    clearTimeout(search.timer);
    search.controller?.abort();
    const q = search.input.value.trim();
    if (!q) {
      search.matches = null;
      search.input.removeAttribute("aria-busy");
      displayCards();
      return;
    }
    const controller = new AbortController();
    search.controller = controller;
    search.input.setAttribute("aria-busy", "true");
    search.timer = setTimeout(async () => {
      try {
        const result = await request(`?q=${encodeURIComponent(q)}`, { signal: controller.signal });
        if (controller.signal.aborted) return;
        search.matches = new Set((result.entries ?? []).map(entry => entry.id));
        displayCards();
      } catch {
        if (controller.signal.aborted) return;
        status.textContent = `Could not update ${search.input.id} results. Edit the search to retry.`;
      } finally {
        if (!controller.signal.aborted) search.input.removeAttribute("aria-busy");
      }
    }, 145);
  }

  function setFeedback(card, message, retry = false) {
    find("[data-save-status]", card).textContent = message;
    find("[data-retry]", card).hidden = !retry;
  }

  function queueSave(card, name, value, immediate = false) {
    const state = stateByCard.get(card);
    state.changes[name] = value;
    clearTimeout(state.timer);
    if (immediate) void save(card);
    else state.timer = setTimeout(() => void save(card), 380);
    updateTotals();
  }

  function readDraft(card) {
    return {
      title: field(card, "title").value,
      groupKey: field(card, "groupKey").value,
      decision: selectedAction(card),
      notes: field(card, "notes").value,
    };
  }

  function applySaved(card, entry) {
    card.dataset.entryId = entry.id;
    card.dataset.submitted = String(entry.isSubmitted);
    find(".entry-state", card).textContent = entry.isSubmitted ? "Submitted" : "";
    find("[data-discard]", card)?.remove();
    stateByCard.get(card).savedPending = entry.isPendingSubmit;
  }

  function patchEntry(id, body) {
    return request(`/entries/${encodeURIComponent(id)}`, { method: "PATCH", body });
  }

  async function createEntry(state, body) {
    if (state.createID) {
      // The earlier POST may have committed before its response was interrupted.
      const snapshot = await request("");
      if (snapshot.entries?.some(entry => entry.id === state.createID)) {
        return patchEntry(state.createID, body);
      }
    } else {
      const bytes = crypto.getRandomValues(new Uint8Array(16));
      state.createID = Array.from(bytes, byte => byte.toString(16).padStart(2, "0")).join("");
    }
    return request("/entries", { method: "POST", body: { id: state.createID, ...body } });
  }

  async function writeChanges(card, state) {
    while (Object.keys(state.changes).length) {
      const changes = state.changes;
      const draft = isDraft(card);
      const body = draft ? readDraft(card) : changes;
      state.changes = {};
      setFeedback(card, "Saving…");
      try {
        const entry = draft
          ? await createEntry(state, body)
          : await patchEntry(card.dataset.entryId, body);
        applySaved(card, entry);
      } catch (error) {
        state.changes = { ...changes, ...state.changes };
        setFeedback(card, `Could not save. ${error.message}`, true);
        return false;
      }
    }
    setFeedback(card, "");
    for (const search of searches) {
      if (search.input.value.trim()) searchEntries(search);
    }
    return true;
  }

  function save(card) {
    const state = stateByCard.get(card);
    clearTimeout(state.timer);
    if (state.inflight) return state.inflight;
    if (!Object.keys(state.changes).length) return Promise.resolve(true);
    if (isDraft(card) && !field(card, "title").value.trim()) {
      setFeedback(card, "Enter a title to save this item.");
      return Promise.resolve(true);
    }
    state.inflight = writeChanges(card, state).finally(() => {
      state.inflight = null;
      updateTotals();
    });
    return state.inflight;
  }

  function addEntry() {
    const firstGroup = [...groups.keys()][0];
    const key = activeGroup ?? firstGroup;
    const group = groups.get(key);
    const card = find("#draft-card").content.firstElementChild.cloneNode(true);
    initialize(card, key);
    find(".entry-list", group).append(card);
    displayCards();
    field(card, "title").focus();
    status.textContent = "";
  }

  function onInput(event) {
    const input = event.target;
    const card = input.closest(".entry");
    if (!card || !input.dataset.field) return;
    if (input.dataset.field === "groupKey") card.dataset.entryGroup = input.value;
    queueSave(card, input.dataset.field, input.value, input.matches("select"));
  }

  function onCardClick(event) {
    const button = event.target.closest("button");
    const card = button?.closest(".entry");
    if (!card) return;
    if (button.hasAttribute("data-action")) {
      const selected = button.getAttribute("aria-pressed") !== "true";
      for (const action of all("[data-action]", card)) {
        action.setAttribute("aria-pressed", String(selected && action === button));
      }
      queueSave(card, "decision", selected ? button.dataset.action : "", true);
    }
    if (button.hasAttribute("data-retry")) void save(card);
    if (button.hasAttribute("data-discard")) {
      if (stateByCard.get(card).inflight) return;
      clearTimeout(stateByCard.get(card).timer);
      card.remove();
      addButton.focus();
      displayCards();
      updateTotals();
    }
  }

  async function syncSubmission() {
    const snapshot = await request("");
    const entries = new Map((snapshot.entries ?? []).map(entry => [entry.id, entry]));
    for (const card of cards()) {
      const entry = entries.get(card.dataset.entryId);
      if (entry) applySaved(card, entry);
    }
    awaitingRefresh = false;
  }

  function setBusy(value) {
    busy = value;
    find("main").inert = value;
    submitTarget.disabled = addButton.disabled = value;
    updateTotals();
  }

  async function submit() {
    setBusy(true);
    status.textContent = awaitingRefresh ? "Syncing deck…" : "Saving and submitting answers…";
    try {
      if (awaitingRefresh) {
        await syncSubmission();
        status.textContent = "Deck synced.";
        return;
      }
      const saved = await Promise.all(cards().map(save));
      if (saved.some(success => !success)) {
        status.textContent = "Retry the failed card saves before submitting.";
        return;
      }
      const target = submitTarget.value;
      const body = target === "original" ? { mode: "original" } : { mode: "new_agent", harness: target };
      const result = await request("/submit", { method: "POST", body });
      const sent = `Sent ${result.count} ${result.count === 1 ? "item" : "items"}.`;
      awaitingRefresh = true;
      status.textContent = sent;
      try {
        await syncSubmission();
      } catch {
        status.textContent = `${sent} Sync the deck to load the submitted state.`;
      }
    } catch (error) {
      status.textContent = error.message;
    } finally {
      setBusy(false);
    }
  }

  const themeSwitch = find("#theme-switch");
  const systemDark = window.matchMedia("(prefers-color-scheme: dark)");
  function updateTheme(isDark) {
    themeSwitch.setAttribute("aria-pressed", String(isDark));
    themeSwitch.textContent = isDark ? "Light theme" : "Dark theme";
  }
  updateTheme(systemDark.matches);
  systemDark.addEventListener("change", event => {
    if (!document.documentElement.dataset.theme) updateTheme(event.matches);
  });
  themeSwitch.addEventListener("click", () => {
    const dark = themeSwitch.getAttribute("aria-pressed") !== "true";
    document.documentElement.dataset.theme = dark ? "dark" : "light";
    updateTheme(dark);
  });

  for (const card of cards()) initialize(card, card.dataset.entryGroup);
  for (const search of searches) search.input.addEventListener("input", () => searchEntries(search));
  for (const button of groupPills) {
    button.addEventListener("click", () => {
      activeGroup = button.hasAttribute("data-all-groups") ? null : button.dataset.groupFilter;
      for (const sibling of groupPills) sibling.setAttribute("aria-pressed", String(button === sibling));
      displayCards();
    });
  }
  sort.addEventListener("change", displayCards);
  addButton.addEventListener("click", addEntry);
  submitButton.addEventListener("click", submit);
  const deckGroups = find("#deck-groups");
  deckGroups.addEventListener("input", onInput);
  deckGroups.addEventListener("click", onCardClick);
  deckGroups.addEventListener("focusout", event => {
    const card = event.target.closest(".entry");
    if (!card) return;
    if (event.target.matches("[data-field]")) void save(card);
    // The next focused element must already be known before moving its card.
    requestAnimationFrame(displayCards);
  });
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) for (const card of cards()) void save(card);
  });
  displayCards();
  updateTotals();
})();
