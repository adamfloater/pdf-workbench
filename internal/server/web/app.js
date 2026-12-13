// PDF Workbench front end (T010 core merge flow; T011 adds thumbnails).
// All server calls carry the per-session token from the meta tag.
const token = document.querySelector('meta[name="workbench-token"]').content;

const els = {
  add: document.getElementById("addBtn"),
  clear: document.getElementById("clearBtn"),
  quit: document.getElementById("quitBtn"),
  merge: document.getElementById("mergeBtn"),
  list: document.getElementById("docList"),
  empty: document.getElementById("emptyState"),
  counter: document.getElementById("counter"),
  rejectedAlert: document.getElementById("rejectedAlert"),
  rejectedList: document.getElementById("rejectedList"),
  errorAlert: document.getElementById("errorAlert"),
  errorText: document.getElementById("errorText"),
  result: document.getElementById("resultBanner"),
  resultText: document.getElementById("resultText"),
  resultWarnings: document.getElementById("resultWarnings"),
  reveal: document.getElementById("revealBtn"),
  backdrop: document.getElementById("modalBackdrop"),
  modalText: document.getElementById("modalText"),
  password: document.getElementById("passwordInput"),
  modalError: document.getElementById("modalError"),
  unlock: document.getElementById("unlockBtn"),
  skip: document.getElementById("skipBtn"),
};

/** Ordered plan: documents in merge order, each with its kept pages. */
let documents = [];
let savedOutputPath = null;
let modalQueue = [];
let modalCurrentId = null;
let busy = false;

async function api(path, body) {
  const res = await fetch(path, {
    method: body === undefined ? "GET" : "POST",
    headers: {
      "X-Workbench-Token": token,
      ...(body === undefined ? {} : { "Content-Type": "application/json" }),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = new Error(data.error || "Something went wrong. Please try again.");
    err.status = res.status;
    err.code = data.code || "";
    throw err;
  }
  return data;
}

function allPages(pageCount) {
  return Array.from({ length: pageCount }, (_, i) => i + 1);
}

function compressRanges(pages) {
  if (!pages.length) return "";
  const sorted = [...pages].sort((a, b) => a - b);
  const parts = [];
  let start = sorted[0], prev = sorted[0];
  for (let i = 1; i <= sorted.length; i++) {
    if (i < sorted.length && sorted[i] === prev + 1) {
      prev = sorted[i];
      continue;
    }
    parts.push(start === prev ? `${start}` : `${start}–${prev}`);
    if (i < sorted.length) { start = sorted[i]; prev = sorted[i]; }
  }
  return parts.join(", ");
}

function pageSummary(doc) {
  if (doc.requiresPassword) return "Password needed";
  if (doc.pages.length === doc.pageCount) {
    return doc.pageCount === 1 ? "1 page" : `${doc.pageCount} pages`;
  }
  return `Pages ${compressRanges(doc.pages)}`;
}

function totalPages() {
  return documents.reduce((n, d) => n + (d.requiresPassword ? 0 : d.pages.length), 0);
}

function showError(message) {
  els.errorText.textContent = message;
  els.errorAlert.hidden = false;
}

function hideError() { els.errorAlert.hidden = true; }

function render() {
  els.list.replaceChildren();
  els.empty.hidden = documents.length > 0;

  documents.forEach((doc, index) => {
    const li = document.createElement("li");
    li.className = "doc-item";

    const order = document.createElement("span");
    order.className = "doc-order";
    order.textContent = String(index + 1);

    const meta = document.createElement("div");
    meta.className = "doc-meta";
    const name = document.createElement("div");
    name.className = "doc-name";
    name.textContent = doc.filename;
    const summary = document.createElement("div");
    summary.className = "doc-summary";
    summary.textContent = pageSummary(doc);
    meta.append(name, summary);

    const actions = document.createElement("div");
    actions.className = "doc-actions";
    const mkBtn = (label, title, fn, disabled) => {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "btn-small";
      b.textContent = label;
      b.title = title;
      b.disabled = Boolean(disabled);
      b.addEventListener("click", fn);
      return b;
    };
    actions.append(
      mkBtn("Move Up", "Move this document earlier", () => move(index, -1), index === 0),
      mkBtn("Move Down", "Move this document later", () => move(index, 1), index === documents.length - 1),
      mkBtn("Pages ▾", "Choose which pages to keep", () => {}, true), // T011 hook
      mkBtn("Remove", "Remove from the list", () => removeAt(index), false),
    );

    li.append(order, meta, actions);
    els.list.appendChild(li);
  });

  const n = documents.length;
  els.counter.textContent =
    `${n} document${n === 1 ? "" : "s"} · ${totalPages()} page${totalPages() === 1 ? "" : "s"}`;
  els.merge.disabled = busy || n === 0;
  els.clear.disabled = busy || n === 0;
}

function move(index, delta) {
  const target = index + delta;
  if (target < 0 || target >= documents.length) return;
  [documents[index], documents[target]] = [documents[target], documents[index]];
  render();
}

function removeAt(index) {
  documents.splice(index, 1);
  hideResult();
  render();
}

function hideResult() {
  els.result.hidden = true;
  savedOutputPath = null;
}

function showRejected(rejected) {
  if (!rejected || !rejected.length) { els.rejectedAlert.hidden = true; return; }
  els.rejectedList.replaceChildren();
  for (const r of rejected) {
    const li = document.createElement("li");
    li.textContent = r.reason;
    els.rejectedList.appendChild(li);
  }
  els.rejectedAlert.hidden = false;
}

// --- password modal ---

function openNextModal() {
  modalCurrentId = modalQueue.shift() ?? null;
  if (modalCurrentId === null) {
    els.backdrop.hidden = true;
    return;
  }
  const doc = documents.find((d) => d.id === modalCurrentId);
  if (!doc) { openNextModal(); return; }
  els.modalText.textContent = `“${doc.filename}” is protected by a password.`;
  els.password.value = "";
  els.modalError.hidden = true;
  els.backdrop.hidden = false;
  els.password.focus();
}

async function submitUnlock() {
  const id = modalCurrentId;
  if (!id) return;
  els.unlock.disabled = true;
  try {
    const updated = await api("/api/unlock", { docId: id, password: els.password.value });
    const doc = documents.find((d) => d.id === id);
    if (doc) {
      doc.pageCount = updated.pageCount;
      doc.requiresPassword = false;
      doc.pages = allPages(updated.pageCount);
    }
    render();
    openNextModal();
  } catch (err) {
    els.modalError.textContent = err.message;
    els.modalError.hidden = false;
  } finally {
    els.unlock.disabled = false;
  }
}

function skipCurrent() {
  const index = documents.findIndex((d) => d.id === modalCurrentId);
  if (index >= 0) documents.splice(index, 1);
  render();
  openNextModal();
}

els.unlock.addEventListener("click", submitUnlock);
els.skip.addEventListener("click", skipCurrent);
els.password.addEventListener("keydown", (e) => {
  if (e.key === "Enter") { e.preventDefault(); submitUnlock(); }
});

// --- add documents ---

function ingest(resp) {
  showRejected(resp.rejected);
  for (const d of resp.documents || []) {
    const doc = {
      id: d.id,
      filename: d.filename,
      sizeBytes: d.sizeBytes,
      pageCount: d.pageCount,
      requiresPassword: d.requiresPassword,
      pages: d.requiresPassword ? [] : allPages(d.pageCount),
    };
    documents.push(doc);
    if (doc.requiresPassword) modalQueue.push(doc.id);
  }
  hideResult();
  render();
  openNextModal();
}

els.add.addEventListener("click", async () => {
  hideError();
  try {
    const resp = await api("/api/pick-files", {});
    if (!resp.canceled) ingest(resp);
  } catch (err) {
    showError(err.message);
  }
});

els.clear.addEventListener("click", () => {
  documents = [];
  modalQueue = [];
  hideResult();
  hideError();
  render();
});

document.getElementById("rejectedDismiss").addEventListener("click", () => {
  els.rejectedAlert.hidden = true;
});
document.getElementById("errorDismiss").addEventListener("click", hideError);

// --- merge & save ---

function formatSize(bytes) {
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

els.merge.addEventListener("click", async () => {
  hideError();
  hideResult();
  busy = true;
  els.merge.textContent = "Merging…";
  render();
  try {
    const save = await api("/api/pick-save", { defaultName: "Merged Document.pdf" });
    if (save.canceled) return;
    const result = await api("/api/merge", {
      slices: documents.map((d) => ({ docId: d.id, pages: d.pages })),
      outputPath: save.outputPath,
    });
    savedOutputPath = result.outputPath;
    els.resultText.textContent =
      `“${result.filename}” · ${result.pageCount} page${result.pageCount === 1 ? "" : "s"} · ${formatSize(result.sizeBytes)}`;
    els.resultWarnings.replaceChildren();
    for (const w of result.warnings || []) {
      const li = document.createElement("li");
      li.textContent = w;
      els.resultWarnings.appendChild(li);
    }
    els.result.hidden = false;
  } catch (err) {
    showError(err.message);
  } finally {
    busy = false;
    els.merge.textContent = "Merge & Save PDF…";
    render();
  }
});

els.reveal.addEventListener("click", async () => {
  if (!savedOutputPath) return;
  try {
    await api("/api/reveal", { path: savedOutputPath });
  } catch (err) {
    showError(err.message);
  }
});

els.quit.addEventListener("click", async () => {
  try { await api("/api/quit", {}); } catch { /* server is going away */ }
  document.body.textContent = "PDF Workbench has closed. You can close this tab.";
});

render();
