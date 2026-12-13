// PDF Workbench front end: core merge flow (T010) plus PDF.js thumbnails,
// per-page delete/restore and Insert Pages (T011).
// Everything is served offline from this origin; the only imports are the
// vendored PDF.js module below.
import * as pdfjsLib from "/vendor/pdfjs/pdf.min.mjs";

pdfjsLib.GlobalWorkerOptions.workerSrc = "/vendor/pdfjs/pdf.worker.min.mjs";

const token = document.querySelector('meta[name="workbench-token"]').content;

const els = {
  add: document.getElementById("addBtn"),
  insert: document.getElementById("insertBtn"),
  insertHint: document.getElementById("insertHint"),
  clear: document.getElementById("clearBtn"),
  quit: document.getElementById("quitBtn"),
  merge: document.getElementById("mergeBtn"),
  mergeHint: document.getElementById("mergeHint"),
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
let insertArmed = false;
const openDrawers = new Set(); // doc ids whose Pages drawer is open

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
  return doc.pages.length ? `Pages ${compressRanges(doc.pages)}` : "No pages kept";
}

function totalPages() {
  return documents.reduce((n, d) => n + (d.requiresPassword ? 0 : d.pages.length), 0);
}

function parseRange(text, maxPage) {
  const trimmed = (text || "").trim();
  if (trimmed === "" || trimmed.toLowerCase() === "all") return allPages(maxPage);
  const pages = new Set();
  const check = (n) => {
    if (!Number.isInteger(n) || n < 1 || n > maxPage) {
      throw new Error(`Pages must be between 1 and ${maxPage}.`);
    }
    return n;
  };
  for (const raw of trimmed.split(",")) {
    const part = raw.trim();
    if (!part) throw new Error("Check the page list — there is an empty entry.");
    const range = part.match(/^(\d+)\s*-\s*(\d+)$/);
    if (range) {
      const lo = check(parseInt(range[1], 10));
      const hi = check(parseInt(range[2], 10));
      if (lo > hi) throw new Error(`“${part}” is backwards — the first page must come before the last.`);
      for (let p = lo; p <= hi; p++) pages.add(p);
    } else if (/^\d+$/.test(part)) {
      pages.add(check(parseInt(part, 10)));
    } else {
      throw new Error(`“${part}” is not a page number or range. Use formats like 1-3, 5.`);
    }
  }
  return [...pages].sort((a, b) => a - b);
}

function showError(message) {
  els.errorText.textContent = message;
  els.errorAlert.hidden = false;
}
function hideError() { els.errorAlert.hidden = true; }

function updateTotals() {
  const n = documents.length;
  const total = totalPages();
  els.counter.textContent =
    `${n} document${n === 1 ? "" : "s"} · ${total} page${total === 1 ? "" : "s"}`;
  const noPages = n > 0 && total === 0;
  els.mergeHint.hidden = !noPages;
  els.merge.disabled = busy || n === 0 || noPages;
  els.clear.disabled = busy || n === 0;
}

function render() {
  els.list.replaceChildren();
  els.empty.hidden = documents.length > 0;
  els.insertHint.hidden = !insertArmed;

  documents.forEach((doc, index) => {
    const wrap = document.createElement("li");
    wrap.className = "doc-item-wrap";

    if (insertArmed) {
      const bar = document.createElement("div");
      bar.className = "insert-here-bar";
      const b = document.createElement("button");
      b.type = "button";
      b.className = "btn-small btn-primary";
      b.textContent = "Insert here";
      b.addEventListener("click", () => chooseInsert(index));
      bar.appendChild(b);
      wrap.appendChild(bar);
    }

    const li = document.createElement("div");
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
    doc._summaryEl = summary;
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
      mkBtn("Pages ▾", "Show, delete or restore pages", () => toggleDrawer(doc), doc.requiresPassword),
      mkBtn("Remove", "Remove from the list", () => removeAt(index), false),
    );

    li.append(order, meta, actions);
    wrap.appendChild(li);

    if (openDrawers.has(doc.id)) {
      wrap.appendChild(buildDrawer(doc));
    }
    els.list.appendChild(wrap);
  });

  updateTotals();
}

function move(index, delta) {
  const target = index + delta;
  if (target < 0 || target >= documents.length) return;
  [documents[index], documents[target]] = [documents[target], documents[index]];
  render();
}

function removeAt(index) {
  openDrawers.delete(documents[index].id);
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

// --- pages drawer: thumbnails, delete/restore, range input ---

function toggleDrawer(doc) {
  if (openDrawers.has(doc.id)) openDrawers.delete(doc.id);
  else openDrawers.add(doc.id);
  render();
}

function buildDrawer(doc) {
  const drawer = document.createElement("div");
  drawer.className = "page-drawer";

  const rangeRow = document.createElement("div");
  rangeRow.className = "range-row";
  const label = document.createElement("label");
  label.htmlFor = `range-${doc.id}`;
  label.textContent = "Keep pages:";
  const input = document.createElement("input");
  input.id = `range-${doc.id}`;
  input.type = "text";
  input.placeholder = `All ${doc.pageCount} pages`;
  input.setAttribute("aria-label", "Pages to keep, for example 1-3, 5");
  const apply = document.createElement("button");
  apply.type = "button";
  apply.className = "btn-small";
  apply.textContent = "Apply";
  const rangeError = document.createElement("span");
  rangeError.className = "range-error";
  rangeError.hidden = true;
  apply.addEventListener("click", () => {
    try {
      doc.pages = parseRange(input.value, doc.pageCount);
      rangeError.hidden = true;
      render();
    } catch (err) {
      rangeError.textContent = err.message;
      rangeError.hidden = false;
    }
  });
  rangeRow.append(label, input, apply, rangeError);
  drawer.appendChild(rangeRow);

  const grid = document.createElement("div");
  grid.className = "thumb-grid";
  const note = document.createElement("p");
  note.className = "drawer-note";
  note.textContent = "Loading page thumbnails…";
  grid.appendChild(note);
  drawer.appendChild(grid);

  renderThumbs(doc, grid, note).catch(() => {
    note.textContent = "The pages of this file could not be shown.";
  });
  return drawer;
}

async function loadPdf(doc) {
  if (!doc._pdf) {
    doc._pdf = await pdfjsLib.getDocument({
      url: "/api/pdf?docId=" + encodeURIComponent(doc.id),
      httpHeaders: { "X-Workbench-Token": token },
    }).promise;
  }
  return doc._pdf;
}

async function renderThumbs(doc, grid, note) {
  let pdf;
  try {
    pdf = await loadPdf(doc);
  } catch {
    note.textContent = "The pages of this file could not be shown.";
    return;
  }
  grid.replaceChildren();
  for (let n = 1; n <= pdf.numPages; n++) {
    const page = await pdf.getPage(n);
    const viewport = page.getViewport({ scale: 0.45 });
    const canvas = document.createElement("canvas");
    canvas.width = Math.ceil(viewport.width);
    canvas.height = Math.ceil(viewport.height);
    await page.render({ canvasContext: canvas.getContext("2d"), viewport }).promise;

    const card = document.createElement("div");
    card.className = "thumb-card" + (doc.pages.includes(n) ? "" : " page-off");
    const label = document.createElement("div");
    label.className = "thumb-label";
    label.textContent = `Page ${n}`;
    const toggle = document.createElement("button");
    toggle.type = "button";
    toggle.className = "btn-small";
    toggle.textContent = doc.pages.includes(n) ? "Delete" : "Restore";
    toggle.addEventListener("click", () => {
      if (doc.pages.includes(n)) {
        doc.pages = doc.pages.filter((p) => p !== n);
      } else {
        doc.pages = [...doc.pages, n].sort((a, b) => a - b);
      }
      card.classList.toggle("page-off", !doc.pages.includes(n));
      toggle.textContent = doc.pages.includes(n) ? "Delete" : "Restore";
      if (doc._summaryEl) doc._summaryEl.textContent = pageSummary(doc);
      updateTotals();
    });
    card.append(canvas, label, toggle);
    grid.appendChild(card);
  }
}

// --- password modal ---

function openNextModal() {
  modalCurrentId = modalQueue.shift() ?? null;
  if (modalCurrentId === null) {
    els.backdrop.hidden = true;
    render();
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
  if (index >= 0) {
    openDrawers.delete(documents[index].id);
    documents.splice(index, 1);
  }
  openNextModal();
}

els.unlock.addEventListener("click", submitUnlock);
els.skip.addEventListener("click", skipCurrent);
els.password.addEventListener("keydown", (e) => {
  if (e.key === "Enter") { e.preventDefault(); submitUnlock(); }
});

// --- adding documents ---

function toLocalDoc(d) {
  return {
    id: d.id,
    filename: d.filename,
    sizeBytes: d.sizeBytes,
    pageCount: d.pageCount,
    requiresPassword: d.requiresPassword,
    pages: d.requiresPassword ? [] : allPages(d.pageCount),
    _pdf: null,
    _summaryEl: null,
  };
}

function ingest(resp) {
  showRejected(resp.rejected);
  for (const d of resp.documents || []) {
    const doc = toLocalDoc(d);
    documents.push(doc);
    if (doc.requiresPassword) modalQueue.push(doc.id);
  }
  hideResult();
  render();
  openNextModal();
}

els.add.addEventListener("click", async () => {
  if (insertArmed) return;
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
  openDrawers.clear();
  insertArmed = false;
  hideResult();
  hideError();
  render();
});

document.getElementById("rejectedDismiss").addEventListener("click", () => {
  els.rejectedAlert.hidden = true;
});
document.getElementById("errorDismiss").addEventListener("click", hideError);

// --- insert pages flow ---

els.insert.addEventListener("click", () => {
  if (documents.length === 0) {
    chooseInsert(0);
    return;
  }
  insertArmed = true;
  render();
  document.getElementById("insertAtEndBtn").focus();
});

document.getElementById("insertCancelBtn").addEventListener("click", () => {
  insertArmed = false;
  render();
});
document.getElementById("insertAtEndBtn").addEventListener("click", () => chooseInsert(documents.length));

async function chooseInsert(index) {
  insertArmed = false;
  hideError();
  let resp;
  try {
    resp = await api("/api/pick-files", {});
  } catch (err) {
    showError(err.message);
    render();
    return;
  }
  if (resp.canceled) { render(); return; }
  showRejected(resp.rejected);
  const fresh = (resp.documents || []).map(toLocalDoc);
  if (fresh.length === 0) { render(); return; }
  documents.splice(index, 0, ...fresh);
  for (const doc of fresh) {
    if (doc.requiresPassword) modalQueue.push(doc.id);
  }
  hideResult();
  // Open the inserted document's drawer so pages can be chosen straight away.
  openDrawers.add(fresh[0].id);
  render();
  openNextModal();
  if (!modalQueue.length && modalCurrentId === null) {
    const input = document.getElementById(`range-${fresh[0].id}`);
    if (input) input.focus();
  }
}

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
