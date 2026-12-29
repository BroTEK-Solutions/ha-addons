const form = document.querySelector("#config-form");
const notice = document.querySelector("#notice");
const runtimeStatus = document.querySelector("#runtime-status");
const settingsRecovery = document.querySelector("#settings-recovery");
const confirmSettingsRecovery = document.querySelector("#confirm-settings-recovery");
const recoverSettingsButton = document.querySelector("#recover-settings");
const testConnectionsButton = document.querySelector("#test-connections");
const discoveredModeChoices = Array.from(document.querySelectorAll('input[name="operation_mode"]'));
const modeChoices = discoveredModeChoices.length > 0 ? discoveredModeChoices : [document.querySelector("#operation_mode")];
const modeSelect = {
  get value() { return modeChoices.find((choice) => choice.checked)?.value || ""; },
  set value(value) { modeChoices.forEach((choice) => { choice.checked = choice.value === value; }); },
  get required() { return modeChoices.some((choice) => choice.required); },
  set required(value) { modeChoices.forEach((choice) => { choice.required = value; }); },
  get disabled() { return modeChoices.every((choice) => choice.disabled); },
  set disabled(value) { modeChoices.forEach((choice) => { choice.disabled = value; }); },
};
const legacyWarning = document.querySelector("#legacy-warning");
const previewPanel = document.querySelector("#config-preview");
const previewText = document.querySelector("#preview-text");
const manualToggle = document.querySelector("#manual_config_enabled");
const manualPanel = document.querySelector("#manual-config-panel");
const fleetReference = document.querySelector("#fleet-reference");
const fleetReferenceManifest = document.querySelector("#fleet-reference-manifest");
const fleetStarterForm = document.querySelector("#fleet-starter-form");
let fleetReferenceFilename = "home-assistant-fleet-pipeline.yaml";
const wizardModeNext = document.querySelector("#wizard-mode-next");
const wizardModeBack = document.querySelector("#wizard-mode-back");
const wizardStarterBack = document.querySelector("#wizard-starter-back");
const wizardStarterReopen = document.querySelector("#wizard-starter-reopen");
let configDirty = false;
let configApplied = false;
let fleetConfigApplied = false;
let restartRequired = false;
let restarting = false;
let actionInFlight = false;
let recoveryInFlight = false;
let safeMode = false;
let alloyReady = false;
let alloyHealthy = false;
let healthPollTimer = null;
let lastStatusMessages = [];
let wizardStep = "mode";
let wizardInitialized = false;
// The two App variants can share an ingress origin, but have different paths.
const fleetStarterRestartKey = `open-fleet-starter:${location.pathname}`;
let openStarterAfterRestart = false;
// Host process visibility as reported by api/status. Only the host-processes
// variant App with protection mode off has it; until it is known, the process
// metrics control stays hidden and is never submitted.
let hostProcessesActive = false;
const defaults = {
  instance_name: "homeassistant-host", metrics_scrape_interval: "60s", fleet_poll_frequency: "1m",
  logs_exclude_addons: "alloy_host", logs_max_age: "24h", log_level: "info",
  host_metrics: true, homeassistant_metrics: false, smart_metrics: false, process_metrics: false,
  alloy_metrics: true, logs_system: true, logs_homeassistant: true, logs_addons: true,
  traces_enabled: false, traces_network_access: false, alloy_profiling: false,
  alloy_disable_telemetry: true,
  live_debugging: false,
  fleet_default_attributes: true,
  manual_config_enabled: false,
};

function setNotice(message, kind = "", { focus = false } = {}) {
  notice.textContent = message;
  notice.className = kind;
  if (focus) {
    notice.scrollIntoView?.({ block: "nearest" });
    notice.focus?.({ preventScroll: true });
  }
}

function renderRuntimeStatus() {
  const messages = restartRequired
    ? ["Saved changes are not running yet. Choose Save & apply or restart the App.", ...lastStatusMessages]
    : lastStatusMessages;
  const text = messages.join(" ");
  if (runtimeStatus.textContent !== text) {
    runtimeStatus.textContent = text;
  }
}

async function loadStatus({ poll = true } = {}) {
  const response = await fetch("api/status", { headers: { Accept: "application/json" }, cache: "no-store" });
  if (!response.ok) {
    if (poll) scheduleFleetHealthPoll();
    return;
  }
  const status = await response.json();
  const messages = [];
  safeMode = Boolean(status.safe_mode);
  settingsRecovery.hidden = !status.recovery_available;
  if (status.settings_readable === false) messages.push("Saved settings cannot be read. Enable Safe mode and restart to archive and reset them.");
  if (status.safe_mode) messages.push("Safe mode is active; saved pipelines are not running.");
  if (!status.alloy_ready) messages.push("Alloy is not ready, but this recovery page remains available.");
  alloyReady = Boolean(status.alloy_ready);
  alloyHealthy = Boolean(status.alloy_healthy);
  if (alloyReady && !alloyHealthy) {
    const detail = status.alloy_health_detail?.trim();
    messages.push(detail ? `Alloy reports ${detail}` : "Alloy has started but one or more components are unhealthy.");
  }
  if (status.manual_override) messages.push("The full manual configuration override is active.");
  const hostProcesses = status.host_processes || {};
  if (hostProcesses.active) {
    messages.push("Host process visibility is active: protection mode is off, so every pipeline, whether generated here, delivered by Fleet Management, appended or manual, can read all host processes and their command lines.");
  } else if (hostProcesses.variant) {
    messages.push("Host process visibility is not active: protection mode is on, so Home Assistant kept the App in its own PID namespace. Turn protection mode off on the App's Info page and restart the App to see host processes.");
  }
  if (hostProcessesActive !== Boolean(hostProcesses.active)) {
    hostProcessesActive = Boolean(hostProcesses.active);
    refreshWizardVisibility();
  }
  lastStatusMessages = messages;
  renderRuntimeStatus();
  updateFleetStarterVisibility();
  if (poll) scheduleFleetHealthPoll();
}

function recoveryDisabled() {
  return actionInFlight || recoveryInFlight || !confirmSettingsRecovery.checked;
}

async function recoverSettings() {
  if (recoveryDisabled()) return;
  recoveryInFlight = true;
  recoverSettingsButton.disabled = true;
  let recovered = false;
  try {
    const response = await fetch("api/recover", {
      method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify({ confirm: true }),
    });
    const data = await response.json();
    if (!response.ok) throw new Error(data.message || "Could not recover saved settings");
    recovered = true;
    // Clear fields absent from the empty store too, so stale values in an
    // already loaded form cannot accidentally repopulate the reset settings.
    form.reset();
    await loadConfig();
    await loadStatus();
    setNotice(data.message, "success");
  } catch (error) {
    setNotice(error.message, "error", { focus: true });
  } finally {
    // A successful reset consumes confirmation even if it changed during refresh.
    if (recovered) confirmSettingsRecovery.checked = false;
    recoveryInFlight = false;
    recoverSettingsButton.disabled = recoveryDisabled();
  }
}

function fleetStarterAvailable() {
  return fleetConfigApplied && modeSelect.value === "fleet" && !manualToggle.checked && configApplied && !safeMode && alloyReady && alloyHealthy;
}

function updateFleetStarterVisibility() {
  const available = fleetStarterAvailable();
  if (wizardStarterReopen) wizardStarterReopen.hidden = !(available && !configDirty);
  if (!wizardInitialized) return;
  if (available && !configDirty && wizardStep === "config" && openStarterAfterRestart) {
    openStarterAfterRestart = false;
    showWizardStep("starter");
  }
  if (!available && wizardStep === "starter") showWizardStep("config");
}

function scheduleFleetHealthPoll() {
  if (restarting) return;
  if (!alloyReady || !alloyHealthy) {
    if (healthPollTimer) return;
    healthPollTimer = setTimeout(() => {
      healthPollTimer = null;
      void loadStatus().catch(() => scheduleFleetHealthPoll());
    }, 2000);
  } else if (healthPollTimer) {
    clearTimeout(healthPollTimer);
    healthPollTimer = null;
  }
}

// Whether a section applies, reading its own mode and step and ignoring where it
// sits. The manual override is its own mode for visibility purposes. Sections
// that list only local or fleet stay hidden exactly as they did when this was
// "", but a section can opt in to break-glass mode with a "manual" token - which
// the Alloy startup flags need, because they apply to a manual configuration
// just as much as to a generated one.
function sectionSelfActive(section, selectedMode) {
  // Host process metrics are offered only where host processes are visible.
  if (section.dataset.hostProcesses !== undefined && !hostProcessesActive) return false;
  const isManualControl = section.dataset.manualControl !== undefined;
  const modeActive = section.dataset.mode === undefined
    || (isManualControl ? manualToggle.checked || selectedMode === "local" : section.dataset.mode.split(/\s+/).includes(selectedMode));
  const stepActive = section.dataset.wizardStep === undefined || section.dataset.wizardStep === wizardStep;
  return modeActive && stepActive;
}

// A section nested inside an inactive one is inactive too, whatever its own mode
// and step say. Reading each section in isolation was a silent trap: the Fleet
// card carries only data-wizard-step, so with Local selected it claimed the
// configuration step, re-enabled fleet_url and fleet_username after their
// data-mode="fleet" container had disabled them, and left two required controls
// enabled inside a hidden container. Native constraint validation then failed on
// fields it could not focus, so reportValidity() rejected the form and every
// Save and Save & restart no-opped with nothing shown to the operator.
//
// Sections are still walked in document order, so a narrower inactive wrapper
// disables the field its active ancestor has just enabled.
function refreshWizardVisibility() {
  const selectedMode = manualToggle.checked ? "manual" : modeSelect.value;
  const sections = Array.from(document.querySelectorAll("[data-mode],[data-wizard-step]"));
  const selfActive = new Map(sections.map((section) => [section, sectionSelfActive(section, selectedMode)]));
  sections.forEach((section) => {
    let active = true;
    for (let node = section; node; node = node.parentElement) {
      if (selfActive.get(node) === false) {
        active = false;
        break;
      }
    }
    section.hidden = !active;
    section.querySelectorAll("input,select,textarea").forEach((field) => {
      const emptySecretClear = field.dataset?.clearSecret !== undefined && field.dataset.configured !== "true";
      field.disabled = !active || emptySecretClear;
    });
  });
}

function setMode(mode) {
  if (mode) modeSelect.value = mode;
  refreshWizardVisibility();
}

function showWizardStep(step) {
  wizardStep = step;
  refreshWizardVisibility();
  window.scrollTo({ top: 0, behavior: "smooth" });
}

function focusWizardStepHeading(step) {
  document.querySelector(`[data-wizard-step="${step}"] h2`)?.focus?.({ preventScroll: true });
}

function setField(name, value) {
  if (name === "operation_mode") {
    modeSelect.value = value ?? "";
    return;
  }
  const field = form.elements.namedItem(name);
  if (!field || field.dataset?.secret !== undefined) return;
  if (field.type === "checkbox") field.checked = Boolean(value);
  else field.value = value ?? "";
}

function setManualOverride(enabled) {
  modeSelect.required = !enabled;
  setMode(modeSelect.value);
  modeSelect.disabled = enabled;
  manualPanel.hidden = !enabled;
  manualPanel.querySelectorAll("input,select,textarea").forEach((field) => {
    field.disabled = !enabled;
    if (field.name === "manual_config") field.required = enabled;
  });
}

async function loadConfig({ quiet = false } = {}) {
  if (!quiet) setNotice("Loading configuration…");
  const response = await fetch("api/config", { headers: { Accept: "application/json" }, cache: "no-store" });
  const data = await response.json();
  if (!response.ok) throw new Error(data.message || "Could not load configuration");
  Object.entries({ ...defaults, ...data.options }).forEach(([name, value]) => setField(name, value));
  modeSelect.value = data.mode_configured && data.mode !== "legacy-hybrid" ? data.mode : "";
  legacyWarning.hidden = !data.legacy_hybrid;
  document.querySelectorAll("[data-secret]").forEach((field) => {
    const configured = Boolean(data.secrets[field.name]);
    field.value = "";
    const clear = form.querySelector(`[data-clear-secret="${field.name}"]`);
    if (clear) {
      clear.checked = false;
      clear.dataset.configured = String(configured);
    }
    field.placeholder = configured ? "Configured — leave blank to keep" : "Not configured";
  });
  setMode(modeSelect.value);
  setManualOverride(manualToggle.checked);
  restartRequired = Boolean(data.restart_required);
  configApplied = !restartRequired;
  fleetConfigApplied = Boolean(data.mode_configured) && data.mode === "fleet" && !data.legacy_hybrid && configApplied && !manualToggle.checked;
  renderRuntimeStatus();
  wizardInitialized = true;
  configDirty = false;
  if (!fleetConfigApplied) openStarterAfterRestart = false;
  showWizardStep(manualToggle.checked || (data.mode_configured && !data.legacy_hybrid) ? "config" : "mode");
  updateFleetStarterVisibility();
  if (!quiet) setNotice("");
}

function serialize() {
  const options = {};
  const secrets = {};
  form.querySelectorAll("[name]:not([disabled]):not([data-secret])").forEach((field) => {
    if (field.type === "radio" && !field.checked) return;
    if (field.type === "checkbox") options[field.name] = field.checked;
    else options[field.name] = field.value;
  });
  form.querySelectorAll("[data-secret]:not([disabled])").forEach((field) => {
    const clear = form.querySelector(`[data-clear-secret="${field.name}"]`);
    if (field.value) secrets[field.name] = field.value;
    else if (clear?.checked && !clear.disabled) secrets[field.name] = "";
  });
  if (!manualToggle.checked && modeSelect.value) options.operation_mode = modeSelect.value;
  options.manual_config_enabled = manualToggle.checked;
  return { options, secrets };
}

function reportSavedFormValidity() {
  const starterFields = Array.from(form.querySelectorAll("[data-starter]"));
  const previousDisabled = starterFields.map((field) => field.disabled);
  starterFields.forEach((field) => { field.disabled = true; });
  const valid = form.reportValidity();
  starterFields.forEach((field, index) => { field.disabled = previousDisabled[index]; });
  return valid;
}

// The Supervisor stops this container while the restart request is still open, so
// a restart that works never answers it. Home Assistant ingress turns that
// dropped upstream connection into a plain 502, which is indistinguishable from a
// refusal unless the body is read: this service always answers with a JSON
// envelope, so any other error body means the App is already going down, which is
// the restart succeeding rather than failing.
async function restartRejection(response) {
  if (response.ok) return null;
  if (!(response.headers?.get("Content-Type") || "").includes("application/json")) return null;
  const data = await response.json().catch(() => null);
  if (!data || data.ok !== false) return null;
  return data.message || "Configuration was saved, but restart could not be requested";
}

const RESTART_PROBE_INTERVAL_MS = 500;
const RESTART_PROBE_TIMEOUT_MS = 60000;
const PROBE_REQUEST_TIMEOUT_MS = 4000;

function setButtonsDisabled(disabled) {
  actionInFlight = disabled;
  const active = document.activeElement;
  let focusedButton = null;
  document.querySelectorAll("button").forEach((button) => {
    if (disabled && button === active && !button.disabled) focusedButton = button;
    button.disabled = disabled;
  });
  if (!disabled) {
    recoverSettingsButton.disabled = recoveryDisabled();
  }
  return focusedButton;
}

function finishButtonAction(focusedButton) {
  setButtonsDisabled(false);
  // Restore focus lost to native disabling, not focus the operator moved.
  if (!focusedButton || document.activeElement !== document.body) return;
  if (focusedButton.closest("[hidden]")) {
    // A successful Fleet apply can open the starter and hide Step 2.
    focusWizardStepHeading(wizardStep);
  } else {
    focusedButton.focus();
  }
}

function reconnectWhileRestarting(observedOutage, openFleetStarter) {
  restarting = true;
  if (healthPollTimer) {
    clearTimeout(healthPollTimer);
    healthPollTimer = null;
  }
  setNotice("Configuration saved. Reconnecting while Alloy restarts…", "success");
  const deadline = Date.now() + RESTART_PROBE_TIMEOUT_MS;
  let outageSeen = observedOutage;

  const scheduleProbe = () => {
    if (Date.now() >= deadline) {
      restarting = false;
      setNotice("Timed out waiting for Alloy to restart. Check the App logs and reload this page.", "error", { focus: true });
      setButtonsDisabled(false);
      scheduleFleetHealthPoll();
      return;
    }
    setTimeout(() => {
      void probe();
    }, RESTART_PROBE_INTERVAL_MS);
  };

  const probe = async () => {
    let controller = null;
    let abortTimer = null;
    const fetchOptions = { headers: { Accept: "application/json" }, cache: "no-store" };
    if (typeof AbortController === "function") {
      controller = new AbortController();
      fetchOptions.signal = controller.signal;
      abortTimer = setTimeout(() => controller.abort(), PROBE_REQUEST_TIMEOUT_MS);
    }
    try {
      const response = await fetch("api/config", fetchOptions);
      if (!response.ok) {
        outageSeen = true;
      } else {
        const contentType = response.headers?.get("Content-Type") || "";
        const data = await response.json().catch(() => null);
        const isJSON = contentType === "" || contentType.includes("application/json");
        if (!isJSON || !data || typeof data !== "object") {
          outageSeen = true;
        } else if (data.restart_required === false || outageSeen) {
          restarting = false;
          if (openFleetStarter) {
            try {
              sessionStorage.setItem(fleetStarterRestartKey, "1");
            } catch {
              // The starter is still reachable from settings if storage is unavailable.
            }
          }
          location.reload();
          return;
        }
      }
    } catch {
      outageSeen = true;
    } finally {
      if (abortTimer !== null) clearTimeout(abortTimer);
    }
    scheduleProbe();
  };

  scheduleProbe();
  return true;
}

async function save(restart) {
  if (actionInFlight || restarting || !reportSavedFormValidity()) return false;
  setNotice("Validating and saving…");
  const focusedButton = setButtonsDisabled(true);
  let keepButtonsDisabled = false;
  try {
    const payload = serialize();
    const openFleetStarter = payload.options.operation_mode === "fleet" && !payload.options.manual_config_enabled;
    const response = await fetch("api/config", {
      method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify(payload),
    });
    const data = await response.json();
    if (!response.ok) throw new Error(data.message || "Could not save configuration");
    previewPanel.hidden = true;
    previewText.value = "";
    configApplied = false;
    fleetConfigApplied = false;
    restartRequired = true;
    configDirty = false;
    renderRuntimeStatus();
    updateFleetStarterVisibility();
    if (restart) {
      setNotice("Configuration saved. Applying changes…", "success");
      let restartResponse;
      let observedOutage = false;
      try {
        restartResponse = await fetch("api/apply", { method: "POST", headers: { Accept: "application/json" } });
      } catch {
        // Supervisor can terminate this add-on before the browser receives the
        // queued-restart response. Reconnect to establish the actual outcome.
        observedOutage = true;
      }
      if (restartResponse) {
        if (restartResponse.status === 200) {
          openStarterAfterRestart = false;
          await loadConfig({ quiet: true });
          setNotice("Alloy configuration reloaded without restarting.", "success");
          // A hot reload can invalidate the last health result. Refresh once
          // without starting another poll loop or changing the apply outcome.
          openStarterAfterRestart = openFleetStarter && fleetConfigApplied;
          await loadStatus({ poll: false }).catch(() => {});
          return true;
        }
        const rejection = await restartRejection(restartResponse);
        if (rejection) throw new Error(rejection);
        if (!restartResponse.ok) observedOutage = true;
      }
      keepButtonsDisabled = true;
      return reconnectWhileRestarting(observedOutage, openFleetStarter);
    } else {
      await loadConfig({ quiet: true });
      setNotice(data.message, "success");
    }
    return true;
  } catch (error) {
    setNotice(error.message, "error", { focus: true });
    return false;
  } finally {
    if (keepButtonsDisabled) {
      // The reconnect probe now owns the lock through `restarting`.
      actionInFlight = false;
    } else {
      finishButtonAction(focusedButton);
    }
  }
}

async function testConnections() {
  if (actionInFlight || restarting || testConnectionsButton.disabled || !reportSavedFormValidity()) return;
  const payload = serialize();
  if (payload.options.manual_config_enabled) {
    setNotice("Connection tests are only available for Fleet and Local destination settings.", "error", { focus: true });
    return;
  }
  setNotice("Testing connections…");
  const focusedButton = setButtonsDisabled(true);
  try {
    const response = await fetch("api/test-connections", {
      method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify(payload),
    });
    if (!response.ok) throw new Error();
    const results = await response.json();
    const names = new Map([["fleet", "Fleet"], ["prometheus", "Prometheus"], ["loki", "Loki"], ["tempo", "Tempo"], ["pyroscope", "Pyroscope"]]);
    const messages = new Map([
      ["ok", "connection accepted"], ["bad_credentials", "check the username and token"],
      ["unreachable", "could not connect"], ["timeout", "timed out"], ["invalid_url", "check the endpoint URL"],
      ["inconclusive", "endpoint responded, but credentials could not be confirmed"],
    ]);
    const summary = results.map(({ destination, status }) =>
      `${names.get(destination) ?? "Destination"}: ${messages.get(status) ?? "test inconclusive"}.`,
    ).join(" ");
    const safeModeNote = safeMode ? " Safe mode does not use stored credentials for tests." : "";
    setNotice((summary || "Enter a destination URL to test its connection.") + safeModeNote);
  } catch {
    setNotice("Could not test connections. Check the selected mode and destination settings.", "error", { focus: true });
  } finally {
    finishButtonAction(focusedButton);
  }
}

async function generateFleetReference() {
  if (configDirty || !configApplied) {
    setNotice("Choose Save & apply before generating the Fleet starter pipeline.", "error", { focus: true });
    return;
  }
  setNotice("Generating Fleet starter pipeline\u2026");
  try {
    const selection = {};
    document.querySelectorAll("[data-starter]").forEach((field) => {
      selection[field.dataset.starter] = field.type === "checkbox" ? field.checked : field.value;
    });
    const response = await fetch("api/fleet-reference", {
      method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify({ selection }),
    });
    const data = await response.json();
    if (!response.ok) throw new Error(data.message || "Could not generate Fleet starter pipeline");
    fleetReferenceManifest.value = data.manifest;
    fleetReferenceFilename = data.filename || fleetReferenceFilename;
    fleetReference.hidden = false;
    setNotice(
      data.manifest.includes("REPLACE-ME")
        ? "Replace every REPLACE-ME value in the manifest, then download it and create the pipeline with gcx."
        : "Fleet starter pipeline is ready. gcx will create it once; later changes belong in Fleet Management.",
      "success",
    );
  } catch (error) {
    setNotice(error.message, "error", { focus: true });
  }
}

// The download carries whatever is in the editor, so an operator's placeholder
// edits are never silently dropped in favour of what the server rendered.
function downloadFleetReference() {
  const manifest = new Blob([fleetReferenceManifest.value], { type: "application/yaml" });
  const href = URL.createObjectURL(manifest);
  const link = document.createElement("a");
  link.href = href;
  link.download = fleetReferenceFilename;
  // Safari ignores a download click on a detached anchor.
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  URL.revokeObjectURL(href);
}

modeChoices.forEach((choice) => choice.addEventListener("change", () => {
  legacyWarning.hidden = true;
  if (manualToggle.checked) {
    manualToggle.checked = false;
    setManualOverride(false);
  }
  setMode(modeSelect.value);
}));
wizardModeNext.addEventListener("click", () => {
  if (!modeSelect.value) {
    setNotice("Choose Fleet Management or Local configuration to continue.", "error", { focus: true });
    return;
  }
  if (manualToggle.checked) {
    manualToggle.checked = false;
    setManualOverride(false);
  }
  setNotice("");
  showWizardStep("config");
  focusWizardStepHeading("config");
});
wizardModeBack.addEventListener("click", () => {
  openStarterAfterRestart = false;
  showWizardStep("mode");
  focusWizardStepHeading("mode");
});
wizardStarterBack.addEventListener("click", () => {
  showWizardStep("config");
  focusWizardStepHeading("config");
});
wizardStarterReopen?.addEventListener("click", () => {
  if (!fleetStarterAvailable() || configDirty) return;
  showWizardStep("starter");
  focusWizardStepHeading("starter");
});
document.querySelector("#preview-config").addEventListener("click", async () => {
  if (actionInFlight || restarting) return;
  previewPanel.hidden = true;
  const focusedButton = setButtonsDisabled(true);
  setNotice("Generating preview…");
  try {
    const response = await fetch("api/preview", { cache: "no-store", headers: { Accept: "application/json" } });
    const data = await response.json();
    if (!response.ok) throw new Error(data.message || "Could not preview saved settings");
    previewText.value = data.config;
    previewPanel.hidden = false;
    setNotice("");
  } catch (error) {
    setNotice(error.message, "error", { focus: true });
  } finally {
    finishButtonAction(focusedButton);
  }
});
document.querySelector("#seed-manual").addEventListener("click", () => {
  const editor = form.elements.namedItem("manual_config");
  if (previewPanel.hidden || !previewText.value) return;
  if (editor.value !== "") {
    setNotice("The manual editor already contains text. Clear it first to use the preview.", "error", { focus: true });
    return;
  }
  manualToggle.checked = true;
  setManualOverride(true);
  editor.value = previewText.value;
  noteFormEdit();
  setNotice("Manual override filled. Review it before saving.");
  editor.focus();
});
manualToggle.addEventListener("change", () => {
  setManualOverride(manualToggle.checked);
  if (!manualToggle.checked && !modeSelect.value) {
    showWizardStep("mode");
    focusWizardStepHeading("mode");
  }
});
// A settings edit makes an already generated manifest stale, so it is withdrawn.
// Editing the manifest itself is transient and must not discard that work.
function noteFormEdit(event) {
  if (event?.target?.dataset?.transient !== undefined) return;
  fleetReference.hidden = true;
  if (event?.target?.dataset?.starter !== undefined) return;
  openStarterAfterRestart = false;
  configDirty = true;
  updateFleetStarterVisibility();
}
form.addEventListener("input", noteFormEdit);
form.addEventListener("change", noteFormEdit);
form.addEventListener("submit", (event) => { event.preventDefault(); void save(false); });
document.querySelector("#save-restart").addEventListener("click", () => { void save(true); });
testConnectionsButton.addEventListener("click", () => { void testConnections(); });
document.querySelector("#generate-fleet-reference").addEventListener("click", () => { void generateFleetReference(); });
document.querySelector("#download-fleet-reference").addEventListener("click", downloadFleetReference);
confirmSettingsRecovery.addEventListener("change", () => {
  recoverSettingsButton.disabled = recoveryDisabled();
});
recoverSettingsButton.addEventListener("click", () => { void recoverSettings(); });
function linkFormHelpDescriptions() {
  const seenIds = new Set();
  document.querySelectorAll("label + .help").forEach((help, index) => {
    const label = help.previousElementSibling;
    const control = label?.control || (label?.htmlFor ? document.getElementById?.(label.htmlFor) : null);
    if (!control) return;
    if (!help.id) {
      const base = control.id || control.name || `field-${index}`;
      let candidate = `${base}-help`;
      if (seenIds.has(candidate) || document.getElementById?.(candidate)) {
        candidate = `${base}-help-${index}`;
      }
      help.id = candidate;
    }
    seenIds.add(help.id);
    const describedBy = (control.getAttribute?.("aria-describedby") || "").split(/\s+/).filter(Boolean);
    if (!describedBy.includes(help.id)) {
      describedBy.push(help.id);
      control.setAttribute?.("aria-describedby", describedBy.join(" "));
    }
  });
}

try {
  const requested = sessionStorage.getItem(fleetStarterRestartKey) === "1";
  sessionStorage.removeItem(fleetStarterRestartKey);
  openStarterAfterRestart = requested;
} catch {
  // A plain settings visit does not require browser storage.
}
linkFormHelpDescriptions();
loadConfig().catch((error) => setNotice(error.message, "error"));
loadStatus().catch(() => scheduleFleetHealthPoll());
