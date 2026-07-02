const state = {
  session: null,
  tags: [],
  entries: [],
};

document.querySelector("#today").textContent = new Intl.DateTimeFormat("ru-RU", {
  weekday: "long",
  day: "numeric",
  month: "long",
  year: "numeric",
}).format(new Date());

document.querySelectorAll("[data-search]").forEach((input) => {
  input.addEventListener("input", () => renderTags(input.dataset.search));
});

document.querySelectorAll("[data-tag-form]").forEach((form) => {
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    const input = form.elements.text;
    const tag = await requestJSON("/api/tags", {
      method: "POST",
      body: JSON.stringify({ kind: form.dataset.tagForm, text: input.value }),
    });
    state.tags.push(tag);
    input.value = "";
    input.focus();
    renderTags(form.dataset.tagForm);
  });
});

document.querySelector("#resetButton").addEventListener("click", async () => {
  if (!confirm("Сбросить текущие колонки? Старые записи останутся в базе для статистики.")) {
    return;
  }

  const nextState = await requestJSON("/api/reset", { method: "POST" });
  applyState(nextState);
});

document.querySelector("#exportButton").addEventListener("click", async () => {
  const text = buildExportText();
  try {
    await navigator.clipboard.writeText(text);
    temporaryButtonText("#exportButton", "Скопировано");
  } catch {
    downloadText(text);
  }
});

load();

async function load() {
  const nextState = await requestJSON("/api/state");
  applyState(nextState);
}

function applyState(nextState) {
  state.session = nextState.session;
  state.tags = nextState.tags || [];
  state.entries = nextState.entries || [];
  renderTags("patterns");
  renderTags("antipatterns");
  renderEntries("patterns");
  renderEntries("antipatterns");
}

function renderTags(kind) {
  const target = document.querySelector(`[data-tags="${kind}"]`);
  const query = document.querySelector(`[data-search="${kind}"]`).value;
  const normalizedQuery = normalize(query);
  const filtered = state.tags.filter(
    (tag) => tag.kind === kind && normalize(tag.text).includes(normalizedQuery),
  );

  target.replaceChildren(
    ...filtered.map((tag) => {
      const item = document.createElement("span");
      item.className = "tag";

      const addButton = document.createElement("button");
      addButton.type = "button";
      addButton.className = "tag-text";
      addButton.textContent = tag.text;
      addButton.addEventListener("click", () => addEntry(kind, tag.text));

      const removeButton = document.createElement("button");
      removeButton.type = "button";
      removeButton.className = "tag-remove";
      removeButton.textContent = "×";
      removeButton.setAttribute("aria-label", `Удалить тег: ${tag.text}`);
      removeButton.addEventListener("click", async () => {
        await deleteTag(tag.id);
      });

      item.append(addButton, removeButton);
      return item;
    }),
  );
}

function renderEntries(kind) {
  const target = document.querySelector(`[data-entries="${kind}"]`);
  const count = document.querySelector(`#${kind}Count`);
  const items = state.entries.filter((entry) => entry.kind === kind);
  count.textContent = String(items.length);

  if (items.length === 0) {
    const empty = document.createElement("li");
    empty.className = "empty";
    empty.textContent =
      kind === "patterns"
        ? "Пока нет отмеченных паттернов."
        : "Пока нет отмеченных антипаттернов.";
    target.replaceChildren(empty);
    return;
  }

  const template = document.querySelector("#entryTemplate");
  target.replaceChildren(
    ...items.map((item) => {
      const node = template.content.firstElementChild.cloneNode(true);
      node.querySelector("time").textContent = formatTime(item.createdAt);
      node.querySelector("span").textContent = item.text;
      node.querySelector("button").addEventListener("click", () => deleteEntry(item.id));
      return node;
    }),
  );
}

async function addEntry(kind, text) {
  const trimmed = text.trim();
  if (!trimmed) {
    return;
  }

  const entry = await requestJSON("/api/entries", {
    method: "POST",
    body: JSON.stringify({ kind, text: trimmed }),
  });
  state.entries.unshift(entry);
  renderEntries(kind);
}

async function deleteTag(id) {
  await requestJSON(`/api/tags/${id}`, { method: "DELETE" });
  state.tags = state.tags.filter((tag) => tag.id !== id);
  renderTags("patterns");
  renderTags("antipatterns");
}

async function deleteEntry(id) {
  const entry = state.entries.find((item) => item.id === id);
  await requestJSON(`/api/entries/${id}`, { method: "DELETE" });
  state.entries = state.entries.filter((item) => item.id !== id);
  if (entry) {
    renderEntries(entry.kind);
  }
}

async function requestJSON(url, options = {}) {
  const response = await fetch(url, {
    headers: { "Content-Type": "application/json" },
    ...options,
  });

  if (!response.ok) {
    const message = await response.text();
    throw new Error(message || `Request failed: ${response.status}`);
  }
  if (response.status === 204) {
    return null;
  }
  return response.json();
}

function buildExportText() {
  const lines = [`Паттерны дня: ${state.session?.day || ""}`, ""];
  lines.push("Паттерны эффективности:");
  lines.push(...formatExportItems(state.entries.filter((entry) => entry.kind === "patterns")));
  lines.push("", "Антипаттерны:");
  lines.push(...formatExportItems(state.entries.filter((entry) => entry.kind === "antipatterns")));
  return lines.join("\n");
}

function formatExportItems(items) {
  if (items.length === 0) {
    return ["- нет записей"];
  }

  return [...items]
    .reverse()
    .map((item) => `- ${formatTime(item.createdAt)} ${item.text}`);
}

function temporaryButtonText(selector, text) {
  const button = document.querySelector(selector);
  const original = button.textContent;
  button.textContent = text;
  setTimeout(() => {
    button.textContent = original;
  }, 1200);
}

function downloadText(text) {
  const blob = new Blob([text], { type: "text/plain;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = `patterns-${state.session?.day || "today"}.txt`;
  link.click();
  URL.revokeObjectURL(url);
}

function formatTime(value) {
  return new Intl.DateTimeFormat("ru-RU", {
    hour: "2-digit",
    minute: "2-digit",
  }).format(new Date(value));
}

function normalize(value) {
  return value.toLocaleLowerCase("ru-RU").trim();
}
