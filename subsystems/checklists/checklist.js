(() => {
  // The record search matcher also accepts case-insensitive subsequences.
  function matches(query, text) {
    let index = 0;
    for (const rune of text.toLowerCase()) {
      if (rune === query[index]) index++;
      if (index === query.length) return true;
    }
    return query.length === 0;
  }

  function searchTerm(input) {
    return Array.from(input.value.trim().toLowerCase());
  }

  function itemOf(row) {
    return {
      row,
      order: Number(row.dataset.order),
      checked: row.querySelector('input').checked,
      title: row.querySelector('[data-title]').textContent,
      notes: row.querySelector('[data-notes]').textContent,
      assignee: row.querySelector('[data-assignee]').textContent,
    };
  }

  function matchesItem(term, item) {
    return matches(term, item.title) || matches(term, item.notes);
  }

  const compare = (a, b) => (a > b) - (a < b);
  const comparators = {
    order: (a, b) => compare(a.order, b.order),
    title: (a, b) => compare(a.title.toLowerCase(), b.title.toLowerCase()),
    checked: (a, b) => compare(a.checked, b.checked),
    assignee: (a, b) => compare(a.assignee.toLowerCase(), b.assignee.toLowerCase()),
  };
  const groupKeys = {
    checked: item => item.checked ? 'Checked' : 'Unchecked',
    assignee: item => item.assignee,
  };

  function groupHeading(key) {
    const row = document.createElement('li');
    row.className = 'group';
    const heading = document.createElement('h2');
    heading.textContent = key || 'Unassigned';
    row.append(heading);
    return row;
  }

  function sortedRows(items, group) {
    const key = groupKeys[group];
    if (!key) return items.map(item => item.row);
    const groups = new Map();
    for (const item of items) {
      const name = key(item);
      if (!groups.has(name)) groups.set(name, [groupHeading(name)]);
      groups.get(name).push(item.row);
    }
    return Array.from(groups.values()).flat();
  }

  function updateProgress(root, items) {
    const total = items.length;
    const done = items.filter(item => item.checked).length;
    const percent = total ? Math.round(done * 100 / total) : 0;
    const progress = root.querySelector('progress');
    progress.max = Math.max(total, 1);
    progress.value = done;
    progress.parentElement.dataset.tone = total === 0 ? 'muted' : done === total ? 'success' : 'info';
    root.querySelector('[data-progress-label]').textContent = `${done}/${total} (${percent}%)`;
  }

  function setup(root) {
    const list = root.querySelector('[data-items]');
    const tools = root.querySelector('[data-tools]');
    const filter = tools.querySelector('[data-filter]');
    const highlight = tools.querySelector('[data-highlight]');
    const state = tools.querySelector('[data-state]');
    const group = tools.querySelector('[data-group]');
    const sort = tools.querySelector('[data-sort]');
    const descending = tools.querySelector('[data-descending]');
    const summary = root.querySelector('[data-summary]');
    const empty = root.querySelector('[data-empty]');
    const rows = Array.from(list.querySelectorAll('[data-item]'));

    function refresh() {
      const active = document.activeElement;
      const keepFocus = list.contains(active);
      const filterTerm = searchTerm(filter);
      const highlightTerm = searchTerm(highlight);
      const items = rows.map(itemOf);
      const visible = items.filter(item => {
        const matchingState = state.value === 'all' || item.checked === (state.value === 'checked');
        return matchingState && matchesItem(filterTerm, item);
      });
      let highlighted = 0;
      for (const item of visible) {
        const match = highlightTerm.length > 0 && matchesItem(highlightTerm, item);
        item.row.dataset.highlighted = String(match);
        if (match) highlighted++;
      }
      const direction = descending.checked ? -1 : 1;
      const by = comparators[sort.value];
      visible.sort((a, b) => direction * by(a, b) || compare(a.order, b.order));
      list.replaceChildren(...sortedRows(visible, group.value));
      if (keepFocus) (list.contains(active) ? active : state).focus({preventScroll: true});

      empty.textContent = items.length === 0 ? 'No items yet.' : '';
      const showing = `${visible.length} of ${items.length} items`;
      summary.textContent = highlightTerm.length ? `${showing} · ${highlighted} highlighted` : showing;
      updateProgress(root, items);
    }

    const editor = root.querySelector('[data-editor]');
    const addButton = editor.querySelector('[data-open-editor]');
    const form = editor.querySelector('[data-add-item]');
    const title = form.elements.namedItem('title');
    const itemTemplate = root.querySelector('[data-item-template]');
    let nextOrder = rows.reduce((next, row) => Math.max(next, Number(row.dataset.order) + 1), 0);

    function closeEditor() {
      form.reset();
      form.hidden = true;
      addButton.hidden = false;
      addButton.focus();
    }

    function enableCheckbox(row) {
      row.querySelector('input').disabled = false;
    }

    rows.forEach(enableCheckbox);
    filter.addEventListener('input', refresh);
    highlight.addEventListener('input', refresh);
    tools.addEventListener('change', refresh);
    list.addEventListener('change', refresh);

    addButton.addEventListener('click', () => {
      addButton.hidden = true;
      form.hidden = false;
      title.focus();
    });
    form.querySelector('[data-cancel]').addEventListener('click', closeEditor);
    form.addEventListener('keydown', event => {
      if (event.key === 'Escape') {
        event.preventDefault();
        closeEditor();
      }
    });
    form.addEventListener('submit', event => {
      event.preventDefault();
      const name = title.value.trim();
      if (!name) {
        title.value = '';
        title.reportValidity();
        return;
      }
      const row = itemTemplate.content.firstElementChild.cloneNode(true);
      row.dataset.order = nextOrder++;
      row.querySelector('[data-title]').textContent = name;
      row.querySelector('[data-assignee]').textContent = form.elements.namedItem('assignee').value.trim();
      row.querySelector('[data-notes]').textContent = form.elements.namedItem('notes').value;
      enableCheckbox(row);
      rows.push(row);
      closeEditor();
      refresh();
    });

    tools.hidden = false;
    summary.hidden = false;
    editor.hidden = false;
    refresh();
  }

  document.querySelectorAll('[data-checklist]').forEach(setup);
})();
