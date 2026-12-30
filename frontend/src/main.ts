import { Events } from "@wailsio/runtime";
import { Service } from "../bindings/github.com/nokura-dev/goJPEGmini/internal/app";
import {
  MetadataMode,
  type BatchCompletedEvent,
  type ProgressEvent,
  type Settings,
  type Statistics,
} from "../bindings/github.com/nokura-dev/goJPEGmini/internal/app/models";

const RING_CIRCUMFERENCE = 2 * Math.PI * 91; // ~571.77

const appShell = document.getElementById("app") as HTMLDivElement;
const totalSavedValueEl = document.getElementById("total-saved-value") as HTMLDivElement;
const dropTitleEl = document.getElementById("drop-title") as HTMLDivElement;
const dropSubtitleEl = document.getElementById("drop-subtitle") as HTMLDivElement;
const statusTextEl = document.getElementById("status-text") as HTMLSpanElement;
const openOutputBtn = document.getElementById("btn-open-output") as HTMLButtonElement;

const maxEdgeInput = document.getElementById("input-max-edge") as HTMLInputElement;
const qualitySelect = document.getElementById("select-quality") as HTMLSelectElement;
const edgeErrorEl = document.getElementById("edge-error") as HTMLDivElement;

const meterProgressEl = document.getElementById("meter-progress") as unknown as SVGCircleElement;
const meterPhotosEl = document.getElementById("meter-photos") as HTMLDivElement;
const meterReducedEl = document.getElementById("meter-reduced") as HTMLDivElement;
const meterSavedEl = document.getElementById("meter-saved") as HTMLDivElement;
const primaryActionBtn = document.getElementById("btn-primary-action") as HTMLButtonElement;
const fabIconPlus = document.getElementById("fab-icon-plus") as unknown as SVGElement;
const fabIconCancel = document.getElementById("fab-icon-cancel") as unknown as SVGElement;

const outputPathEl = document.getElementById("output-path") as HTMLInputElement;
const browseBtn = document.getElementById("btn-browse") as HTMLButtonElement;

const settingsBtn = document.getElementById("btn-settings") as HTMLButtonElement;
const settingsModal = document.getElementById("settings-modal") as HTMLDivElement;
const closeModalBtn = document.getElementById("btn-close-modal") as HTMLButtonElement;
const metadataSelect = document.getElementById("select-metadata") as HTMLSelectElement;
const modalStatsSummaryEl = document.getElementById("modal-stats-summary") as HTMLSpanElement;
const resetStatsBtn = document.getElementById("btn-reset-stats") as HTMLButtonElement;

const simNormalBtn = document.getElementById("btn-sim-normal") as HTMLButtonElement;
const simNegativeBtn = document.getElementById("btn-sim-negative") as HTMLButtonElement;
const simErrorBtn = document.getElementById("btn-sim-error") as HTMLButtonElement;

const macControls = document.getElementById("mac-controls") as HTMLDivElement;
const macCloseBtn = document.getElementById("btn-mac-close") as HTMLButtonElement;
const macMinBtn = document.getElementById("btn-mac-min") as HTMLButtonElement;
const macMaxBtn = document.getElementById("btn-mac-max") as HTMLButtonElement;

const winControls = document.getElementById("win-controls") as HTMLDivElement;
const winMinBtn = document.getElementById("btn-win-min") as HTMLButtonElement;
const winMaxBtn = document.getElementById("btn-win-max") as HTMLButtonElement;
const winCloseBtn = document.getElementById("btn-win-close") as HTMLButtonElement;

let currentSettings: Settings = {
  outputDirectory: "",
  maxLongEdge: 1600,
  targetScore: 90,
  metadataMode: MetadataMode.MetadataKeep,
};
let isProcessing = false;
let pendingPaths: string[] = [];

// Show macOS traffic lights on the top-left, or Windows controls on the top-right.
const isMac = navigator.userAgent.toLowerCase().includes("mac");
if (isMac) {
  macControls.hidden = false;
} else {
  winControls.hidden = false;
}

function formatTotalSaved(bytes: number): string {
  const abs = Math.abs(bytes);
  const sign = bytes < 0 ? "-" : "";
  if (abs >= 1_000_000_000) {
    return `${sign}${(abs / 1_000_000_000).toFixed(2)} GB`;
  }
  return `${sign}${(abs / 1_000_000).toFixed(2)} MB`;
}

function formatMBValue(bytes: number): string {
  return (bytes / 1_000_000).toFixed(2);
}

function setProgressRing(fraction: number): void {
  const clamped = Math.max(0, Math.min(1, fraction));
  meterProgressEl.setAttribute("stroke-dasharray", RING_CIRCUMFERENCE.toFixed(2));
  meterProgressEl.setAttribute(
    "stroke-dashoffset",
    (RING_CIRCUMFERENCE * (1 - clamped)).toFixed(2)
  );
}

function setAppState(state: "idle" | "drag-over" | "processing" | "completed" | "error"): void {
  appShell.dataset.state = state;
  isProcessing = state === "processing";

  fabIconPlus.toggleAttribute("hidden", isProcessing);
  fabIconCancel.toggleAttribute("hidden", !isProcessing);
  primaryActionBtn.classList.toggle("is-cancel", isProcessing);
  primaryActionBtn.title = isProcessing ? "Cancel processing" : "Add JPEG files";
  primaryActionBtn.setAttribute("aria-label", primaryActionBtn.title);
}

function renderSettings(settings: Settings): void {
  currentSettings = settings;
  maxEdgeInput.value = String(settings.maxLongEdge);
  qualitySelect.value = String(settings.targetScore);
  metadataSelect.value = settings.metadataMode;
  outputPathEl.value = settings.outputDirectory;
  outputPathEl.title = settings.outputDirectory;
}

function renderStats(stats: Statistics): void {
  totalSavedValueEl.textContent = formatTotalSaved(stats.totalSavedBytes);
  totalSavedValueEl.classList.toggle("is-negative", stats.totalSavedBytes < 0);
  modalStatsSummaryEl.textContent = `${stats.totalPhotos} photos · ${formatTotalSaved(stats.totalSavedBytes)} saved`;
}

function renderBatchMetrics(
  processed: number,
  total: number,
  rate: number,
  savedBytes: number
): void {
  if (isProcessing && total > 0) {
    meterPhotosEl.textContent = `${processed}/${total}`;
  } else {
    meterPhotosEl.textContent = String(processed).padStart(3, "0");
  }
  const pct = Math.round(rate * 100);
  meterReducedEl.textContent = `${pct}%`;
  meterReducedEl.classList.toggle("is-negative", pct < 0);

  meterSavedEl.textContent = formatMBValue(savedBytes);
  meterSavedEl.classList.toggle("is-negative", savedBytes < 0);
}

async function persistSettings(partial: Partial<Settings>): Promise<void> {
  const next: Settings = { ...currentSettings, ...partial };
  try {
    const saved = await Service.SaveSettings(next);
    renderSettings(saved);
  } catch (err) {
    console.error("Failed to save settings:", err);
  }
}

async function handleInputPaths(paths: string[]): Promise<void> {
  if (paths.length === 0) return;

  const result = await Service.AddFiles(paths);
  if (result.status === "awaiting_output") {
    pendingPaths = paths;
    statusTextEl.textContent = result.message || "Select an output folder first.";
    openOutputBtn.hidden = true;
    const selected = await Service.SelectOutputFolder();
    if (selected) {
      currentSettings.outputDirectory = selected;
      outputPathEl.value = selected;
      outputPathEl.title = selected;
      const retry = pendingPaths;
      pendingPaths = [];
      await handleInputPaths(retry);
    } else {
      pendingPaths = [];
      statusTextEl.textContent = "Canceled (no output folder selected).";
    }
    return;
  }

  if (result.status === "empty") {
    statusTextEl.textContent = result.message || "No JPEG files found.";
    openOutputBtn.hidden = true;
    return;
  }

  setAppState("processing");
  dropTitleEl.textContent = "OPTIMIZING PHOTOS...";
  dropSubtitleEl.textContent = `Processing ${result.count} file(s)`;
  statusTextEl.textContent = "Starting...";
  openOutputBtn.hidden = true;
}

// Control listeners
maxEdgeInput.addEventListener("change", () => {
  const val = Number.parseInt(maxEdgeInput.value, 10);
  if (!Number.isInteger(val) || val < 1 || maxEdgeInput.value.trim() === "") {
    maxEdgeInput.classList.add("is-invalid");
    edgeErrorEl.classList.add("is-error");
    edgeErrorEl.textContent = "Max long edge must be a positive integer.";
    return;
  }
  maxEdgeInput.classList.remove("is-invalid");
  edgeErrorEl.classList.remove("is-error");
  edgeErrorEl.textContent = "SSIMULACRA2 (perceptual quality)";
  void persistSettings({ maxLongEdge: val });
});

qualitySelect.addEventListener("change", () => {
  const val = Number.parseInt(qualitySelect.value, 10);
  void persistSettings({ targetScore: val });
});

metadataSelect.addEventListener("change", () => {
  const mode = metadataSelect.value as MetadataMode;
  void persistSettings({ metadataMode: mode });
});

browseBtn.addEventListener("click", async () => {
  try {
    const dir = await Service.SelectOutputFolder();
    if (dir) {
      currentSettings.outputDirectory = dir;
      outputPathEl.value = dir;
      outputPathEl.title = dir;
      statusTextEl.textContent = "";
    }
  } catch (err) {
    console.error("SelectOutputFolder failed:", err);
  }
});

primaryActionBtn.addEventListener("click", async () => {
  if (isProcessing) {
    await Service.CancelProcessing();
    return;
  }
  try {
    const files = await Service.SelectFiles();
    if (files && files.length > 0) {
      await handleInputPaths(files);
    }
  } catch (err) {
    console.error("SelectFiles failed:", err);
  }
});

openOutputBtn.addEventListener("click", async () => {
  try {
    await Service.OpenOutputFolder();
  } catch (err) {
    console.error("OpenOutputFolder failed:", err);
  }
});

// Settings modal
settingsBtn.addEventListener("click", () => {
  settingsModal.hidden = false;
  metadataSelect.focus();
});

closeModalBtn.addEventListener("click", () => {
  settingsModal.hidden = true;
  settingsBtn.focus();
});

settingsModal.addEventListener("click", (e) => {
  if (e.target === settingsModal) {
    settingsModal.hidden = true;
  }
});

document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && !settingsModal.hidden) {
    settingsModal.hidden = true;
    settingsBtn.focus();
  }
});

resetStatsBtn.addEventListener("click", async () => {
  const stats = await Service.ResetStatistics();
  renderStats(stats);
});

// Phase 0 simulation triggers
async function runSimulation(mode: "normal" | "negative" | "error"): Promise<void> {
  settingsModal.hidden = true;
  setAppState("processing");
  dropTitleEl.textContent = "OPTIMIZING PHOTOS...";
  dropSubtitleEl.textContent = `Simulation: ${mode}`;
  statusTextEl.textContent = "Starting...";
  openOutputBtn.hidden = true;
  await Service.SimulateBatch(mode);
}

simNormalBtn.addEventListener("click", () => void runSimulation("normal"));
simNegativeBtn.addEventListener("click", () => void runSimulation("negative"));
simErrorBtn.addEventListener("click", () => void runSimulation("error"));

// Custom window buttons (macOS top-left / Windows top-right)
macCloseBtn.addEventListener("click", () => void Service.WindowClose());
macMinBtn.addEventListener("click", () => void Service.WindowMinimize());
macMaxBtn.addEventListener("click", () => void Service.WindowToggleMaximise());

winMinBtn.addEventListener("click", () => void Service.WindowMinimize());
winMaxBtn.addEventListener("click", () => void Service.WindowToggleMaximise());
winCloseBtn.addEventListener("click", () => void Service.WindowClose());

// HTML5 drag visual feedback (actual OS paths arrive via Wails "files:dropped" event)
let dragDepth = 0;
window.addEventListener("dragenter", (e) => {
  e.preventDefault();
  dragDepth++;
  if (!isProcessing) {
    setAppState("drag-over");
  }
});
window.addEventListener("dragover", (e) => {
  e.preventDefault();
});
window.addEventListener("dragleave", (e) => {
  e.preventDefault();
  dragDepth = Math.max(0, dragDepth - 1);
  if (dragDepth === 0 && appShell.dataset.state === "drag-over") {
    setAppState("idle");
  }
});
window.addEventListener("drop", (e) => {
  e.preventDefault();
  dragDepth = 0;
  if (appShell.dataset.state === "drag-over") {
    setAppState("idle");
  }
});

// Wails events
Events.On("files:dropped", (ev) => {
  const paths = ev.data as string[];
  void handleInputPaths(paths);
});

Events.On("job:progress", (ev) => {
  const p = ev.data as ProgressEvent;
  if (appShell.dataset.state !== "processing") {
    setAppState("processing");
  }
  setProgressRing(p.fraction);
  renderBatchMetrics(p.processed, p.total, p.reductionRate, p.savedBytes);
  statusTextEl.textContent = p.errors > 0
    ? `${p.currentFile} (${p.errors} error(s))`
    : p.currentFile;
});

Events.On("batch:completed", (ev) => {
  const c = ev.data as BatchCompletedEvent;
  const succeeded = c.processed - c.errors;

  if (c.state === "canceled") {
    setAppState("idle");
    setProgressRing(c.total > 0 ? c.processed / c.total : 0);
    renderBatchMetrics(succeeded, c.total, c.reductionRate, c.savedBytes);
    dropTitleEl.textContent = "DROP JPEG FILES / FOLDERS HERE";
    dropSubtitleEl.textContent = "Optimize your photos automatically";
    statusTextEl.textContent = c.message || "Canceled.";
    openOutputBtn.hidden = currentSettings.outputDirectory === "";
    return;
  }

  if (c.errors > 0) {
    setAppState("error");
    dropTitleEl.textContent = "COMPLETED WITH ERRORS";
    dropSubtitleEl.textContent = `${succeeded} succeeded, ${c.errors} failed`;
    statusTextEl.textContent = c.message || `${c.errors} file(s) failed.`;
  } else {
    setAppState("completed");
    dropTitleEl.textContent = "OPTIMIZATION COMPLETE";
    dropSubtitleEl.textContent = `${c.processed} photo(s) processed`;
    statusTextEl.textContent = c.savedBytes < 0 ? "Output is larger than original." : "";
  }

  setProgressRing(1);
  renderBatchMetrics(c.processed, c.total, c.reductionRate, c.savedBytes);
  openOutputBtn.hidden = currentSettings.outputDirectory === "";
});

Events.On("settings:updated", (ev) => {
  renderSettings(ev.data as Settings);
});

Events.On("stats:updated", (ev) => {
  renderStats(ev.data as Statistics);
});

// Initial bootstrap
function clearInitialFocus(): void {
  const active = document.activeElement;
  if (active instanceof HTMLElement && active !== document.body) {
    active.blur();
  }
}

async function init(): Promise<void> {
  setProgressRing(0);
  clearInitialFocus();
  requestAnimationFrame(clearInitialFocus);
  try {
    const [settings, stats] = await Promise.all([
      Service.GetSettings(),
      Service.GetStatistics(),
    ]);
    renderSettings(settings);
    renderStats(stats);
  } catch (err) {
    console.error("Initial load failed:", err);
  }
}

void init();
