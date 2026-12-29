import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";

const require = createRequire(import.meta.url);
const appPath = fileURLToPath(new URL("../ui/static/app.js", import.meta.url));

const html = await readFile(new URL("../ui/static/index.html", import.meta.url), "utf8");
const css = await readFile(new URL("../ui/static/app.css", import.meta.url), "utf8");
assert.match(html, /<input[^>]+name="operation_mode"[^>]+type="radio"/, "mode choice must use accessible radio cards");
assert.doesNotMatch(html, /<select id="operation_mode"/, "mode choice must not use a select");
assert.match(html, /name="fleet_default_attributes"[^>]+type="checkbox"[^>]+checked/, "Fleet mode must default to exposing built-in collector attributes");
const appSource = await readFile(new URL("../ui/static/app.js", import.meta.url), "utf8");
assert.match(appSource, /field\.type === "radio" && !field\.checked/, "only the selected mode radio must be serialized");
assert.match(appSource, /field\.dataset\?\.secret/, "configuration loading must tolerate grouped radio fields");
assert.match(appSource, /options\.operation_mode = modeSelect\.value;/, "the selected mode must still be saved while its wizard step is hidden");
assert.match(appSource, /if \(name === "operation_mode"\) \{\s+modeSelect\.value = value \?\? "";/, "radio-group configuration must use the mode adapter");
assert.match(appSource, /event\?\.target\?\.dataset\?\.starter !== undefined/, "starter-only edits must not dirty saved settings");
assert.match(html, /data-mode="local fleet"[\s\S]*name="instance_name"/, "collector identity must remain configurable in Fleet mode");
assert.match(html, /data-manual-control/, "the manual override control must have its own recovery section");
assert.match(appSource, /options\.manual_config_enabled = manualToggle\.checked;/, "disabling manual override must always be serialized");
assert.match(appSource, /const selectedMode = manualToggle\.checked \? "manual" : modeSelect\.value;/, "manual override must hide generated pipeline controls without losing the selected mode");
assert.match(html, /data-mode="local fleet manual"[\s\S]*name="alloy_additional_args"/, "Alloy startup flags must stay editable during a manual override");
assert.match(html, /data-mode="local fleet"><label for="log_level"/, "the generated log level must not be offered for a manual configuration");
assert.match(html, /data-mode="local"><label for="additional_config"/, "appended River blocks must stay Local-only");
assert.match(appSource, /if \(manualToggle\.checked\) \{\s+manualToggle\.checked = false;\s+setManualOverride\(false\);/, "choosing a wizard mode must leave manual override before Fleet configuration is shown");
assert.match(appSource, /let alloyReady = false;/, "Fleet starter availability must track readiness separately from health");
assert.match(appSource, /!alloyReady \|\| !alloyHealthy/, "Fleet starter must require both readiness and health");
assert.match(appSource, /setTimeout\(\(\) => \{\s+healthPollTimer = null;\s+void loadStatus\(\)\.catch/, "the UI must keep checking health while Fleet starts");
assert.match(html, /id="fleet-reference-manifest"/, "the generated manifest must be editable in place");
assert.match(html, /id="download-fleet-reference"/, "the edited manifest must be downloadable");
assert.match(html, /data-wizard-step="mode"/, "mode selection must be a distinct wizard step");
assert.match(html, /data-wizard-step="config"/, "configuration must be a distinct wizard step");
assert.match(html, /data-wizard-step="starter"/, "the Fleet starter must be a distinct wizard step");
assert.match(html, /id="wizard-mode-next"/, "mode selection must have an explicit continue action");
assert.match(css, /\[hidden\] \{ display:none !important; \}/, "wizard-hidden steps must override component display rules");
assert.match(css, /\.mode-cards input \{[^}]*pointer-events:none;/, "hidden mode radios must not overlap and intercept the other card");
assert.match(appSource, /function showWizardStep\(step\)/, "wizard navigation must activate one step at a time");
assert.match(appSource, /for \(let node = section; node; node = node\.parentElement\)/, "a nested section must inherit its container's inactive state");
assert.match(html, /<div data-mode="fleet"[\s\S]*?name="fleet_url"[^>]*required/, "the required Fleet URL must sit inside the Fleet mode container");
assert.match(appSource, /function reportSavedFormValidity\(\)/, "starter controls must be excluded from saved-form validation");
assert.match(appSource, /let safeMode = false;/, "Fleet starter visibility must track Safe mode");
assert.match(appSource, /configApplied && !safeMode && alloyReady && alloyHealthy/, "Fleet starter must stay hidden during Safe mode");
assert.match(appSource, /available && !configDirty && wizardStep === "config"/, "health polling must not hide unsaved Fleet settings");

assert.match(html, /data-starter="smart_metrics"[^>]+type="checkbox"/, "Fleet starter must offer smart_metrics");
assert.match(html, /name="smart_metrics"[^>]+type="checkbox"/, "Local metrics must offer smart_metrics");
assert.match(appSource, /smart_metrics:\s*false/, "UI defaults must keep smart_metrics off by default");

// #465 AC1..AC3 live_debugging HTML and default checks
assert.match(html, /data-mode="local fleet"[^>]*><label class="switch"><input name="live_debugging" type="checkbox"(?![^>]*checked)/, "AC1: live_debugging toggle must be visible in Local and Fleet modes and off by default");
assert.doesNotMatch(html, /data-starter="live_debugging"/, "AC2: Fleet starter must not offer live_debugging");
assert.match(html, /name="live_debugging"[\s\S]*?raw telemetry/i, "AC3: live_debugging help text must state that it shows raw telemetry");
assert.match(appSource, /live_debugging:\s*false/, "UI defaults must keep live_debugging off by default");

// #474 AC1..AC3 HTML structure checks
assert.match(html, /data-starter="alloy_metrics"[^>]+type="checkbox"[^>]+checked/, "AC1: Fleet starter must enable alloy_metrics by default");
assert.match(html, /data-starter="logs_system"[^>]+type="checkbox"[^>]+checked/, "AC1: Fleet starter must enable logs_system by default");
assert.match(html, /data-starter="logs_addons"[^>]+type="checkbox"[^>]+checked/, "AC1: Fleet starter must enable logs_addons by default");
assert.match(html, /data-starter="homeassistant_metrics"[^>]+type="checkbox"(?![^>]*checked)/, "AC1: Fleet starter must default homeassistant_metrics off");
assert.match(html, /id="wizard-starter-reopen"[^>]*hidden/, "AC2: Fleet starter reopen button must start hidden");
assert.match(html, /data-wizard-step="mode"[\s\S]*?<p class="eyebrow">Step 1<\/p>/, "AC3: Step 1 eyebrow must be 'Step 1'");
assert.match(html, /data-wizard-step="config"[\s\S]*?<p class="eyebrow">Step 2<\/p>/, "AC3: Step 2 eyebrow must be 'Step 2'");
assert.match(html, /data-wizard-step="starter"[\s\S]*?<p class="eyebrow">Step 3 \(optional\)<\/p>/, "AC3: Step 3 eyebrow must be 'Step 3 (optional)'");
assert.doesNotMatch(html, /Step [123] of 3/, "AC3: step headings must not claim 'of 3'");

const secretField = {
  name: "loki_password",
  dataset: { secret: "" },
  value: "replacement-token",
  placeholder: "Configured — leave blank to keep",
  disabled: false,
};
const clearSecret = { checked: true, disabled: true, dataset: { clearSecret: "loki_password" } };
const formListeners = {};
const modeListeners = {};
const modeSelect = { value: "local", checked: false, required: true, disabled: false, addEventListener(event, listener) { modeListeners[event] = listener; } };
const manualListeners = {};
const manualToggle = { name: "manual_config_enabled", type: "checkbox", checked: false, dataset: {}, addEventListener(event, listener) { manualListeners[event] = listener; } };
let seedManual;
const previewPanel = { hidden: true };
const previewText = { value: "" };
const manualField = { focus() {}, name: "manual_config", disabled: true, required: false, value: "", dataset: {} };
const manualPanel = {
  hidden: true,
  querySelectorAll() { return [manualField]; },
};
const form = {
  elements: {
    namedItem(name) {
      if (name === "process_metrics") return processMetricsField;
      if (name === "smart_metrics") return smartMetricsField;
      if (name === "live_debugging") return liveDebuggingField;
      return name === "manual_config_enabled" ? manualToggle : name === "manual_config" ? manualField : null;
    },
  },
  querySelector(selector) {
    return selector === '[data-clear-secret="loki_password"]' ? clearSecret : null;
  },
  querySelectorAll(selector) {
    if (selector === "[name]:not([disabled]):not([data-secret])") {
      return [logLevelField, liveDebuggingField, additionalArgsField, additionalConfigField, smartMetricsField, processMetricsField, fleetUrlField, fleetUsernameField]
        .filter((field) => !field.disabled);
    }
    if (selector === "[data-secret]:not([disabled])") return secretField.disabled ? [] : [secretField];
    if (selector === "label + .help") return labelHelpFixtures;
    return [];
  },
  addEventListener(event, listener) { formListeners[event] = listener; },
  reportValidity() { return true; },
};
const notice = {
  textContent: "",
  className: "",
  scrollIntoView(options) {
    noticeScrolls.push(options);
  },
  focus(options) {
    noticeFocuses.push(options);
    globalThis.document.activeElement = notice;
  },
};
const noticeScrolls = [];
const noticeFocuses = [];
const runtimeStatusTag = html.match(/<aside\b[^>]*\bid="runtime-status"[^>]*>/)?.[0] ?? "";
assert.match(runtimeStatusTag, /\brole="status"/, "runtime status must be a live region from page load");
assert.doesNotMatch(runtimeStatusTag, /\s(?:aria-)?hidden\b/, "empty runtime status must not be hidden at page load");
const runtimeStatus = { textContent: "", hidden: false };
const legacyWarning = { hidden: false };
const fleetReference = { hidden: true };
const fleetReferenceManifest = { value: "", dataset: { transient: "" } };
let generateFleetReference;
let downloadFleetReference;
const fleetReferenceButton = { addEventListener(_event, listener) { generateFleetReference = listener; } };
const downloadButton = { addEventListener(_event, listener) { downloadFleetReference = listener; } };
const downloadLink = { href: "", download: "", clicked: 0, click() { this.clicked += 1; } };
const revoked = [];
const wizardListeners = {};
const wizardModeNext = { addEventListener(event, listener) { wizardListeners[`next:${event}`] = listener; } };
const wizardModeBack = { addEventListener(event, listener) { wizardListeners[`back:${event}`] = listener; } };
const wizardStarterBack = { addEventListener(event, listener) { wizardListeners[`starterBack:${event}`] = listener; } };
const wizardStarterReopen = { hidden: true, disabled: false, addEventListener(event, listener) { wizardListeners[`starterReopen:${event}`] = listener; } };
const modeStep = { dataset: { wizardStep: "mode" }, hidden: false, querySelectorAll() { return [modeSelect]; } };
const configHeading = { dataset: { wizardStep: "config" }, hidden: true, querySelectorAll() { return []; } };
let modeStepHeadingFocuses = 0;
let configStepHeadingFocuses = 0;
let starterStepHeadingFocuses = 0;
const modeStepHeading = {
  tagName: "H2",
  tabIndex: -1,
  focus() {
    modeStepHeadingFocuses += 1;
    globalThis.document.activeElement = modeStepHeading;
  },
};
const configStepHeading = {
  tagName: "H2",
  tabIndex: -1,
  focus() {
    configStepHeadingFocuses += 1;
    globalThis.document.activeElement = configStepHeading;
  },
};
const starterStepHeading = {
  tagName: "H2",
  tabIndex: -1,
  focus() {
    starterStepHeadingFocuses += 1;
    globalThis.document.activeElement = starterStepHeading;
  },
};
const manualSection = { dataset: { mode: "local", manualControl: "", wizardStep: "config" }, hidden: true, querySelectorAll() { return [manualToggle, manualField]; } };
// The advanced section and the two field wrappers that narrow themselves to the
// modes which consume them. Document order matters exactly as it does in the
// page: the section enables its descendants, then a narrower wrapper disables
// the field that does not apply.
const logLevelField = { name: "log_level", value: "info", disabled: true, dataset: {} };
const liveDebuggingField = { name: "live_debugging", type: "checkbox", checked: false, disabled: true, dataset: {} };
const additionalArgsField = { name: "alloy_additional_args", value: "--disable-support-bundle", disabled: true, dataset: {} };
const additionalConfigField = { name: "additional_config", value: "", disabled: true, dataset: {} };
const advancedSection = {
  dataset: { mode: "local fleet manual", wizardStep: "config" },
  hidden: true,
  querySelectorAll() { return [logLevelField, liveDebuggingField, additionalArgsField, additionalConfigField]; },
};
const logLevelWrapper = { dataset: { mode: "local fleet" }, hidden: true, querySelectorAll() { return [logLevelField]; } };
const liveDebuggingWrapper = { dataset: { mode: "local fleet" }, hidden: true, querySelectorAll() { return [liveDebuggingField]; } };
const additionalConfigWrapper = { dataset: { mode: "local" }, hidden: true, querySelectorAll() { return [additionalConfigField]; } };
// Host process metrics are offered in Local mode only where host process
// visibility is active; otherwise the control stays hidden and is never submitted.
const processMetricsField = { name: "process_metrics", type: "checkbox", checked: false, disabled: false, dataset: {} };
const processMetricsWrapper = { dataset: { mode: "local", hostProcesses: "" }, hidden: false, querySelectorAll() { return [processMetricsField]; } };
const smartMetricsField = { name: "smart_metrics", type: "checkbox", checked: false, disabled: false, dataset: {} };
const localMetricsWrapper = { dataset: { mode: "local" }, hidden: false, querySelectorAll() { return [smartMetricsField]; } };
const localSecretSection = {
  dataset: { mode: "local", wizardStep: "config" },
  hidden: true,
  querySelectorAll() { return [secretField, clearSecret]; },
};
const starterHostMetricsField = { dataset: { starter: "host_metrics" }, type: "checkbox", checked: true };
const starterHomeAssistantMetricsField = { dataset: { starter: "homeassistant_metrics" }, type: "checkbox", checked: false };
const starterAlloyMetricsField = { dataset: { starter: "alloy_metrics" }, type: "checkbox", checked: true };
const starterSmartMetricsField = { dataset: { starter: "smart_metrics" }, type: "checkbox", checked: false };
const starterLogsSystemField = { dataset: { starter: "logs_system" }, type: "checkbox", checked: true };
const starterLogsHomeAssistantField = { dataset: { starter: "logs_homeassistant" }, type: "checkbox", checked: true };
const starterLogsAddonsField = { dataset: { starter: "logs_addons" }, type: "checkbox", checked: true };
const starterTracesEnabledField = { dataset: { starter: "traces_enabled" }, type: "checkbox", checked: false };
const starterAlloyProfilingField = { dataset: { starter: "alloy_profiling" }, type: "checkbox", checked: false };
const allStarterFields = [
  starterHostMetricsField,
  starterHomeAssistantMetricsField,
  starterAlloyMetricsField,
  starterSmartMetricsField,
  starterLogsSystemField,
  starterLogsHomeAssistantField,
  starterLogsAddonsField,
  starterTracesEnabledField,
  starterAlloyProfilingField,
];
let hostProcessStatus = { variant: false, active: false };
let configFixture = null;
// The Fleet container and the card nested inside it, exactly as the page nests
// them: the container carries the mode, the card carries only the wizard step.
// Reading the card on its own re-enables required Fleet fields while Local
// configuration is selected, which is what silently broke every Save.
const fleetUrlField = { name: "fleet_url", value: "", disabled: false, required: true, dataset: {} };
const fleetUsernameField = { name: "fleet_username", value: "", disabled: false, required: true, dataset: {} };
const fleetContainer = {
  dataset: { mode: "fleet" },
  hidden: true,
  parentElement: null,
  querySelectorAll() { return [fleetUrlField, fleetUsernameField]; },
};
const fleetCard = {
  dataset: { wizardStep: "config" },
  hidden: true,
  parentElement: fleetContainer,
  querySelectorAll() { return [fleetUrlField, fleetUsernameField]; },
};
const fleetStarterForm = {
  dataset: { wizardStep: "starter" },
  hidden: true,
  parentElement: fleetContainer,
  querySelectorAll() { return allStarterFields; },
};
function actionButton(type = "button") {
  let disabled = false;
  return {
    type,
    get disabled() { return disabled; },
    set disabled(value) {
      disabled = value;
      if (value && document.activeElement === this) document.activeElement = document.body;
    },
    addEventListener(_event, listener) { this.click = listener; },
    focus() { document.activeElement = this; },
    closest(selector) { return selector === "[hidden]" && configHeading.hidden ? configHeading : null; },
  };
}
const previewButton = actionButton();
const previewSaved = () => previewButton.click();
const saveButton = actionButton("submit");
const testConnectionsButton = actionButton();
const saveRestartButton = actionButton();
const saveAndRestart = () => saveRestartButton.click();
const requests = [];
// How the mocked api/apply call answers: "accepted" is this service's own
// reply, "gateway" is the plain 502 Home Assistant ingress synthesizes once
// Supervisor has stopped the container, and "rejected" is this service reporting
// that Supervisor refused the restart.
let restartOutcome = "accepted";
const restartResponses = {
  reloaded: { ok: true, status: 200 },
  accepted: {
    ok: true,
    status: 202,
    headers: { get: () => "application/json" },
    json: async () => ({ ok: true, message: "Restart requested." }),
  },
  gateway: {
    ok: false,
    status: 502,
    headers: { get: () => "text/plain; charset=utf-8" },
    json: async () => { throw new SyntaxError("Unexpected token '5'"); },
  },
  rejected: {
    ok: false,
    status: 502,
    headers: { get: () => "application/json" },
    json: async () => ({ ok: false, message: "Supervisor returned 400 Bad Request" }),
  },
};

const settingsRecovery = { hidden: true };
const confirmSettingsRecovery = { checked: false, addEventListener(_event, handler) { this.onChange = handler; } };
const recoverSettingsButton = { disabled: true, addEventListener(_event, handler) { this.onClick = handler; } };
let recoveryResponseOverride = null;
let settingsUnreadable = false;
form.reset = () => { manualToggle.checked = false; manualField.value = ""; };

let labelHelpFixtures = [];
let elementByIdMap = {};

globalThis.document = {
  activeElement: null,
  getElementById(id) {
    return elementByIdMap[id] || null;
  },
  querySelector(selector) {
    if (selector === "#config-form") return form;
    if (selector === "#notice") return notice;
    if (selector === "#runtime-status") return runtimeStatus;
    if (selector === "#settings-recovery") return settingsRecovery;
    if (selector === "#confirm-settings-recovery") return confirmSettingsRecovery;
    if (selector === "#recover-settings") return recoverSettingsButton;
    if (selector === "#operation_mode") return modeSelect;
    if (selector === "#legacy-warning") return legacyWarning;
    if (selector === "#config-preview") return previewPanel;
    if (selector === "#preview-text") return previewText;
    if (selector === "#preview-config") return previewButton;
    if (selector === "#seed-manual") return { addEventListener(_, fn) { seedManual = fn; } };
    if (selector === "#manual_config_enabled") return manualToggle;
    if (selector === "#manual-config-panel") return manualPanel;
    if (selector === "#fleet-reference") return fleetReference;
    if (selector === "#fleet-reference-manifest") return fleetReferenceManifest;
    if (selector === "#generate-fleet-reference") return fleetReferenceButton;
    if (selector === "#download-fleet-reference") return downloadButton;
    if (selector === "#save-restart") return saveRestartButton;
    if (selector === "#test-connections") return testConnectionsButton;
    if (selector === "#wizard-mode-next") return wizardModeNext;
    if (selector === "#wizard-mode-back") return wizardModeBack;
    if (selector === "#wizard-starter-back") return wizardStarterBack;
    if (selector === "#wizard-starter-reopen") return wizardStarterReopen;
    if (selector === "#fleet-starter-form") return fleetStarterForm;
    if (selector === '[data-wizard-step="mode"] h2') return modeStepHeading;
    if (selector === '[data-wizard-step="config"] h2') return configStepHeading;
    if (selector === '[data-wizard-step="starter"] h2') return starterStepHeading;
    return null;
  },
  querySelectorAll(selector) {
    if (selector === "button") {
      return [
        previewButton,
        saveButton,
        saveRestartButton,
        testConnectionsButton,
        recoverSettingsButton,
        wizardModeNext,
        wizardModeBack,
        wizardStarterBack,
        wizardStarterReopen,
        fleetReferenceButton,
        downloadButton,
      ];
    }
    if (selector === "[data-secret]") return [secretField];
    if (selector === "[data-starter]") return allStarterFields;
    // Document order, as the real querySelectorAll returns it: a container
    // always precedes the section nested inside it.
    if (selector === "[data-mode],[data-wizard-step]") {
      return [
        modeStep,
        configHeading,
        fleetContainer,
        fleetCard,
        fleetStarterForm,
        advancedSection,
        logLevelWrapper,
        liveDebuggingWrapper,
        additionalConfigWrapper,
        localMetricsWrapper,
        localSecretSection,
        processMetricsWrapper,
        manualSection,
      ];
    }
    if (selector === "label + .help") return labelHelpFixtures;
    return [];
  },
  createElement() { return downloadLink; },
  body: {
    attached: [],
    appendChild(node) { this.attached.push(node); },
    removeChild(node) { this.attached = this.attached.filter((each) => each !== node); },
  },
};
globalThis.Blob = class { constructor(parts) { this.parts = parts; } };
globalThis.URL = Object.assign(globalThis.URL, {
  createObjectURL(blob) { return `blob:${blob.parts.join("")}`; },
  revokeObjectURL(href) { revoked.push(href); },
});
let reloadCount = 0;
globalThis.location = { hostname: "example.ui.nabu.casa", pathname: "/alloy/", reload() { reloadCount += 1; } };
globalThis.window = { scrollTo() {} };
const storedSessionValues = new Map();
globalThis.sessionStorage = {
  getItem(key) { return storedSessionValues.get(key) ?? null; },
  setItem(key, value) { storedSessionValues.set(key, String(value)); },
  removeItem(key) { storedSessionValues.delete(key); },
};
let statusFixture = null;
let statusGetError = null;
let configGetOverride = null;
let configPostOverride = null;
const rawSetTimeout = globalThis.setTimeout;
const rawClearTimeout = globalThis.clearTimeout;
const activeBackgroundTimers = new Set();
globalThis.setTimeout = (callback, delay = 0, ...args) => {
  const id = rawSetTimeout(() => {
    activeBackgroundTimers.delete(id);
    callback(...args);
  }, delay);
  if (delay > 0) {
    activeBackgroundTimers.add(id);
    if (typeof id?.unref === "function") id.unref();
  }
  return id;
};
globalThis.clearTimeout = (id) => {
  activeBackgroundTimers.delete(id);
  rawClearTimeout(id);
};
function clearBackgroundTimers() {
  for (const id of activeBackgroundTimers) rawClearTimeout(id);
  activeBackgroundTimers.clear();
}
globalThis.fetch = async (url, options = {}) => {
  requests.push({ url, method: options.method || "GET", body: options.body });
  if (url === "api/preview") return { ok: true, json: async () => ({ config: 'logging { level = "info" }\n' }) };
  if (url === "api/status" && statusGetError) throw statusGetError;
  if (url === "api/apply") return restartResponses[restartOutcome];
  if (url === "api/config" && options.method !== "POST" && configGetOverride) {
    return configGetOverride();
  }
  if (url === "api/config" && options.method === "POST" && configPostOverride) {
    return configPostOverride();
  }
  if (url === "api/config" && options.method !== "POST" && settingsUnreadable) {
    return { ok: false, json: async () => ({ message: "Saved settings cannot be read" }) };
  }
  if (url === "api/recover") {
    const response = await (recoveryResponseOverride ?? { ok: true, json: async () => ({ message: "Previous settings archived" }) });
    if (response.ok) settingsUnreadable = false;
    return response;
  }
  return {
    ok: true,
    async json() {
      if (url === "api/status") {
        if (statusFixture) return statusFixture;
        return {
          alloy_ready: false, safe_mode: true, manual_override: true, recovery_available: true,
          settings_readable: !settingsUnreadable, host_processes: hostProcessStatus,
        };
      }
      if (url === "api/fleet-reference" && options.method === "POST") {
        return {
          manifest: "kind: Pipeline\nspec:\n  contents: |-\n    url = \"https://REPLACE-ME.invalid/api/prom/push\"\n",
          filename: "home-assistant-fleet-pipeline.yaml",
        };
      }
      if (url === "api/config" && options.method === "POST") {
        return { ok: true, message: "saved" };
      }
      if (url === "api/test-connections" && options.method === "POST") {
        return [
          { destination: "loki", status: "bad_credentials" },
          { destination: "tempo", status: "ok" },
          { destination: "pyroscope", status: "timeout" },
        ];
      }
      if (configFixture) return configFixture;
      return {
        options: { manual_config_enabled: true, manual_config: "logging {}" },
        secrets: { loki_password: false },
        mode: "local",
        legacy_hybrid: false,
        restart_required: false,
        mode_configured: false,
      };
    },
  };
};

require(appPath);
await new Promise((resolve) => setTimeout(resolve, 0));

assert.equal(secretField.value, "", "reload must discard a typed secret");
assert.equal(clearSecret.checked, false, "reload must reset the clear-secret control");
assert.equal(manualToggle.checked, true, "reload must restore manual override state");
assert.equal(manualPanel.hidden, false, "enabled manual override must expose its editor");
assert.equal(manualField.disabled, false, "enabled manual override must submit its editor");
assert.equal(modeSelect.required, false, "manual override must not require an operation mode");
assert.equal(modeSelect.disabled, true, "manual override must exclude generated mode settings");
assert.equal(modeStep.hidden, true, "a manual-only recovery configuration must not be trapped on mode selection");
assert.equal(configHeading.hidden, false, "a manual-only recovery configuration must open the configuration step");
assert.equal(manualSection.hidden, false, "a manual-only recovery configuration must keep its editor reachable");
assert.equal(runtimeStatus.hidden, false, "recovery state must be visible");
assert.match(runtimeStatus.textContent, /Safe mode is active/);
assert.match(runtimeStatus.textContent, /Alloy is not ready/);

wizardListeners["back:click"]();
assert.equal(modeStep.hidden, false, "manual recovery must allow returning to mode selection");
assert.equal(modeSelect.disabled, false, "mode choices must become usable on the mode step");
modeSelect.checked = true;
wizardListeners["next:click"]();
assert.equal(manualToggle.checked, false, "confirming a preselected mode must leave manual override without a change event");
assert.equal(configHeading.hidden, false, "the recovered mode choice must advance to configuration");

// No destination endpoint is configured; generation must work anyway.
starterSmartMetricsField.checked = true;
generateFleetReference();
await new Promise((resolve) => setTimeout(resolve, 0));
await new Promise((resolve) => setTimeout(resolve, 0));
const fleetRefRequest = requests.filter(({ url, method }) => url === "api/fleet-reference" && method === "POST").pop();
assert.equal(JSON.parse(fleetRefRequest.body).selection.smart_metrics, true, "Fleet starter must send smart_metrics selection");
assert.equal(fleetReference.hidden, false, "a generated manifest must be shown");
assert.match(
  fleetReferenceManifest.value,
  /REPLACE-ME/,
  "the editor must hold the rendered manifest including its placeholders",
);
assert.match(notice.textContent, /Replace every REPLACE-ME/, "the UI must ask for the placeholders to be replaced");

manualToggle.checked = false;
manualListeners.change();
formListeners.submit({ preventDefault() {} });
await new Promise((resolve) => setTimeout(resolve, 0));
const saveRequest = requests.find(({ url, method }) => url === "api/config" && method === "POST");
assert.equal(JSON.parse(saveRequest.body).options.manual_config_enabled, false, "turning off manual override must persist even after its panel is hidden");

// The operator edits the placeholders in the editor. That must neither withdraw
// the panel nor be discarded by the download.
fleetReferenceManifest.value = fleetReferenceManifest.value.replace(
  "https://REPLACE-ME.invalid/api/prom/push",
  "https://prom-prod.grafana.net/api/prom/push",
);
formListeners.input({ target: fleetReferenceManifest });
assert.equal(fleetReference.hidden, false, "editing the manifest must not withdraw it");

downloadFleetReference();
assert.equal(downloadLink.clicked, 1, "the download button must trigger a download");
assert.equal(downloadLink.download, "home-assistant-fleet-pipeline.yaml");
assert.match(
  downloadLink.href,
  /prom-prod\.grafana\.net/,
  "the download must carry the edited manifest, not the rendered one",
);
assert.ok(!downloadLink.href.includes("REPLACE-ME"), "the replaced placeholder must not survive in the download");
assert.deepEqual(revoked, [downloadLink.href], "the object URL must be released");
assert.deepEqual(document.body.attached, [], "the download anchor must not be left in the document");

// A settings change invalidates the rendered manifest and blocks regeneration
// until it is applied, because the manifest is rendered from stored settings.
const referencePosts = () => requests.filter(({ url, method }) => url === "api/fleet-reference" && method === "POST").length;
const issuedBeforeEdit = referencePosts();
formListeners.input({ target: { dataset: {} } });
assert.equal(fleetReference.hidden, true, "changing a setting must withdraw the stale manifest");
generateFleetReference();
await new Promise((resolve) => setTimeout(resolve, 0));
assert.equal(referencePosts(), issuedBeforeEdit, "edited settings must not render a manifest before restart");
assert.match(notice.textContent, /Save & apply/, "the UI must explain how to apply edited settings");
// Save & restart: the restart request is expected not to answer, because
// Supervisor stops this container while it is still open. Ingress reports that as
// a plain 502, which must be read as "already restarting" rather than as a
// failure - the previous behavior showed a red error on every successful restart.
clearBackgroundTimers();
const scheduled = [];
const realSetTimeout = globalThis.setTimeout;
const realClearTimeout = globalThis.clearTimeout;
globalThis.setTimeout = (callback, delay) => {
  scheduled.push({ callback, delay });
  return scheduled.length;
};
globalThis.clearTimeout = () => {};
// The click handler does not return its promise, so the save has to be given the
// ticks it needs before its outcome is inspected.
const settle = async () => {
  for (let tick = 0; tick < 8; tick += 1) await new Promise((resolve) => rawSetTimeout(resolve, 0));
};

restartOutcome = "reloaded";
saveAndRestart();
await settle();
assert.equal(saveRestartButton.disabled, false, "a hot reload must unlock controls");
assert.equal(scheduled.length, 0, "hot reload does not poll for a restart");
assert.doesNotMatch(runtimeStatus.textContent, /saved changes are not running yet/i);

// A restart Supervisor actually refused still has to surface: that answer comes
// from this service, as its JSON envelope, and never from ingress.
scheduled.length = 0;
restartOutcome = "rejected";
saveAndRestart();
await settle();
assert.equal(notice.className, "error", "a Supervisor refusal must still be reported");
assert.match(notice.textContent, /Supervisor returned 400 Bad Request/, "the Supervisor message must reach the operator");
assert.equal(saveRestartButton.disabled, false, "a refused restart must unlock buttons immediately");
assert.equal(scheduled.length, 0, "a refused restart must not schedule a reconnect probe");

scheduled.length = 0;
reloadCount = 0;
restartOutcome = "gateway";
saveAndRestart();
await settle();
assert.equal(notice.className, "success", "an ingress 502 after a restart request must not be shown as an error");
assert.match(notice.textContent, /Reconnecting while Alloy restarts/, "the UI must reconnect instead of reporting failure");
assert.equal(saveRestartButton.disabled, true, "Save & restart must keep buttons disabled while probing for recovery");
const gatewayProbe = scheduled.find(({ delay }) => delay > 0 && delay < 5000);
assert.ok(gatewayProbe, "the UI must probe for recovery rather than waiting blindly");
gatewayProbe.callback();
await settle();
assert.equal(reloadCount, 1, "gateway 502 restart must reload once recovery JSON returns");

// The ordinary answer, for hosts where the response wins the race.
scheduled.length = 0;
reloadCount = 0;
restartOutcome = "accepted";
saveAndRestart();
await settle();
assert.equal(notice.className, "success");
assert.equal(saveRestartButton.disabled, true, "accepted restart must keep buttons disabled while probing");
const acceptedProbe = scheduled.find(({ delay }) => delay > 0 && delay < 5000);
assert.ok(acceptedProbe, "an accepted restart must schedule recovery probes");
acceptedProbe.callback();
await settle();
assert.equal(reloadCount, 1, "accepted restart must reload once restart_required clears");

globalThis.setTimeout = realSetTimeout;
globalThis.clearTimeout = realClearTimeout;

// One source of truth for the stability level: the Native App option. The ingress
// form must not offer it, or the two would disagree.
assert.doesNotMatch(html, /name="alloy_stability_level"/, "the stability level must not be an ingress form field");
assert.doesNotMatch(appSource, /alloy_stability_level/, "the ingress UI must not carry a stability level default");

// Break-glass mode still starts Alloy from this App's own startup flags, so the
// flags that apply to any configuration have to stay reachable while the manual
// override is on. The ones that only reach a generated configuration must not.
manualToggle.checked = true;
manualListeners.change();
assert.equal(advancedSection.hidden, false, "startup flags must stay visible during a manual override");
assert.equal(additionalArgsField.disabled, false, "additional startup flags must stay editable during a manual override");
assert.equal(logLevelField.disabled, true, "the generated log level must not be offered for a manual configuration");
assert.equal(liveDebuggingField.disabled, true, "generated live debugging must not be offered for a manual configuration");
assert.equal(additionalConfigField.disabled, true, "appended River blocks must stay Local-only");

formListeners.submit({ preventDefault() {} });
await new Promise((resolve) => setTimeout(resolve, 0));
await new Promise((resolve) => setTimeout(resolve, 0));
const overrideSave = requests.filter(({ url, method }) => url === "api/config" && method === "POST").pop();
const overrideOptions = JSON.parse(overrideSave.body).options;
assert.equal(overrideOptions.alloy_additional_args, "--disable-support-bundle", "an edited startup flag must be saved from break-glass mode");
assert.ok(!("log_level" in overrideOptions), "a hidden generated setting must not be submitted");
assert.ok(!("live_debugging" in overrideOptions), "a hidden live_debugging setting must not be submitted from manual mode");
assert.ok(!("additional_config" in overrideOptions), "a hidden Local-only setting must not be submitted");

// Choosing Local leaves break-glass mode and restores every generated control.
modeSelect.checked = true;
modeListeners.change();
assert.equal(manualToggle.checked, false, "choosing a mode must leave the manual override");
assert.equal(logLevelField.disabled, false, "returning to Local must restore the generated log level");
assert.equal(liveDebuggingField.disabled, false, "returning to Local must restore live debugging");
assert.equal(additionalConfigField.disabled, false, "returning to Local must restore appended River blocks");

// The Fleet card is nested inside the Fleet mode container and carries only a
// wizard step of its own. Reading each section in isolation let it re-enable
// fleet_url and fleet_username after the container had disabled them, leaving
// two required controls enabled inside a hidden container: native constraint
// validation then failed on fields it could not focus, so Save and Save &
// restart aborted with no request and no message.
assert.equal(fleetUrlField.disabled, true, "Local configuration must disable the nested Fleet card's required URL");
assert.equal(fleetUsernameField.disabled, true, "Local configuration must disable the nested Fleet card's required username");
assert.equal(fleetCard.hidden, true, "a card inside a hidden mode container must stay hidden");

// The same leak also submitted the inactive mode's fields, so a Local save wrote
// whatever the hidden Fleet inputs held over the stored Fleet configuration.
const configSaves = () => requests.filter(({ url, method }) => url === "api/config" && method === "POST");
// Earlier saves are still in `requests`, so count them first and pin that this
// submit issued its own POST rather than reading the previous one back.
const savesBeforeLocal = configSaves().length;
formListeners.submit({ preventDefault() {} });
await new Promise((resolve) => setTimeout(resolve, 0));
await new Promise((resolve) => setTimeout(resolve, 0));
assert.equal(configSaves().length, savesBeforeLocal + 1, "the Local save must reach the server");
const localOptions = JSON.parse(configSaves().pop().body).options;
assert.ok(!("fleet_url" in localOptions), "a Local save must not submit the inactive Fleet URL");
assert.ok(!("fleet_username" in localOptions), "a Local save must not submit the inactive Fleet username");
// Without host process visibility, Local mode does not offer process metrics
// and a save leaves any stored value untouched. (Visibility is checked below with
// a Local configuration loaded; this save ran while Local was selected.)
assert.ok(!("process_metrics" in localOptions), "a save without host process visibility must not submit process metrics");
assert.doesNotMatch(runtimeStatus.textContent, /host process|host PID/i, "a default install must not mention host processes");

// Inheriting the container's state must not strand Fleet mode itself.
modeSelect.value = "fleet";
modeSelect.checked = true;
modeListeners.change();
assert.equal(fleetCard.hidden, false, "choosing Fleet must reveal its configuration card");
assert.equal(fleetUrlField.disabled, false, "choosing Fleet must restore its required URL");
assert.equal(fleetUsernameField.disabled, false, "choosing Fleet must restore its required username");

console.log("PASS: configuration reload resets secret controls");
console.log("PASS: a restart that stops this App is not reported as a failure");
console.log("PASS: startup flags stay editable during a manual override");
console.log("PASS: a nested Fleet card cannot re-enable its required fields in Local configuration");

// The reset control must remain available independently of a failed config
// fetch; status is the separate recovery channel, not the damaged store.
// Evict the cached CommonJS module so app.js runs from a truly fresh page boot
// when api/config fails.
settingsRecovery.hidden = true;
settingsUnreadable = true;
notice.textContent = "";
notice.className = "";
delete require.cache[appPath];
require(appPath);
await new Promise((resolve) => setTimeout(resolve, 0));
assert.equal(notice.className, "error", "failed config load on fresh boot must report an error notice");
assert.match(notice.textContent, /Saved settings cannot be read/);
assert.equal(settingsRecovery.hidden, false, "failed config load must not hide safe-mode recovery");
assert.equal(recoverSettingsButton.disabled, true, "recovery requires explicit confirmation");
confirmSettingsRecovery.checked = true;
confirmSettingsRecovery.onChange();
assert.equal(recoverSettingsButton.disabled, false);

const recoveryPosts = () => requests.filter(({ url, method }) => url === "api/recover" && method === "POST");
const beforeRecovery = recoveryPosts().length;
let finishRecovery;
recoveryResponseOverride = new Promise((resolve) => { finishRecovery = resolve; });
recoverSettingsButton.onClick();
assert.equal(recoverSettingsButton.disabled, true, "submitting recovery must disable the button");
confirmSettingsRecovery.checked = false;
confirmSettingsRecovery.onChange();
confirmSettingsRecovery.checked = true;
confirmSettingsRecovery.onChange();
assert.equal(recoverSettingsButton.disabled, true, "recovery must stay disabled when confirmation is rechecked while pending");
recoverSettingsButton.onClick(); // Deliver a click even while the button is disabled.
assert.deepEqual(recoveryPosts().slice(beforeRecovery).map(({ body }) => JSON.parse(body)), [{ confirm: true }],
  "a pending recovery must reject repeat clicks");
finishRecovery({ ok: false, json: async () => ({ message: "Could not archive settings" }) });
await settle();
assert.equal(notice.className, "error", "failed recovery must report the error");
assert.match(notice.textContent, /Could not archive settings/);
assert.equal(recoverSettingsButton.disabled, false, "failed recovery must allow a retry if still confirmed");

recoveryResponseOverride = null;
let finishRecoveryReload;
const recoveryReload = new Promise((resolve) => { finishRecoveryReload = resolve; });
configGetOverride = () => recoveryReload;
recoverSettingsButton.onClick();
await settle();
assert.equal(recoveryPosts().length, beforeRecovery + 2, "recovery must accept a retry after failure");
confirmSettingsRecovery.checked = false;
confirmSettingsRecovery.onChange();
confirmSettingsRecovery.checked = true;
confirmSettingsRecovery.onChange();
assert.equal(recoverSettingsButton.disabled, true, "recovery must stay disabled while refreshing the reset settings");
await previewSaved();
assert.equal(recoverSettingsButton.disabled, true, "another action must not unlock pending recovery");
configGetOverride = null;
finishRecoveryReload({ ok: true, json: async () => ({ options: {}, secrets: {} }) });
await settle();
assert.equal(confirmSettingsRecovery.checked, false, "successful recovery must clear confirmation");
assert.equal(recoverSettingsButton.disabled, true, "successful recovery must prevent accidental repeated resets");
assert.match(notice.textContent, /Previous settings archived/);
console.log("PASS: failed settings loads retain the explicit safe-mode recovery flow");

// The recovery action reloads both the configuration and the status in the
// live app.js instance, so use it here to present each host process state.
async function reloadPage() {
  confirmSettingsRecovery.checked = true;
  confirmSettingsRecovery.onChange();
  recoverSettingsButton.onClick();
  await settle();
}
configFixture = {
  options: { operation_mode: "local", prometheus_url: "https://prom.example.net/api/prom/push", process_metrics: true },
  secrets: {}, mode: "local", mode_configured: true, legacy_hybrid: false, restart_required: false,
};
// The fake stands for the Local radio; the Fleet checks above repointed it.
modeSelect.value = "local";

// The variant with protection mode off: Local mode offers the generated
// pipeline, and the status line says every pipeline source can see the host.
hostProcessStatus = { variant: true, active: true };
await reloadPage();
assert.equal(manualToggle.checked, false, "the Local fixture must have loaded");
assert.equal(processMetricsWrapper.hidden, false, "Local mode must offer process metrics where visibility is active");
assert.equal(processMetricsField.disabled, false, "the offered process metrics control must be editable");
assert.equal(processMetricsField.checked, true, "the stored process metrics selection must be shown");
assert.match(runtimeStatus.textContent, /Host process visibility is active: protection mode is off/);
assert.match(runtimeStatus.textContent, /delivered by Fleet Management/, "the exposure of every pipeline source must be stated");

// The variant with protection mode on: nothing to offer, and the status says why.
hostProcessStatus = { variant: true, active: false };
await reloadPage();
assert.equal(processMetricsWrapper.hidden, true, "process metrics must stay hidden without visibility");
assert.equal(processMetricsField.disabled, true, "hidden process metrics must not be submitted");
assert.match(runtimeStatus.textContent, /Host process visibility is not active: protection mode is on/, "inactive visibility and its cause must be reported");

// The standard App: never offered, never mentioned.
hostProcessStatus = { variant: false, active: false };
await reloadPage();
assert.equal(processMetricsWrapper.hidden, true);
assert.doesNotMatch(runtimeStatus.textContent, /host process|host PID/i, "the standard App must not mention host processes");
assert.equal(smartMetricsField.checked, false, "smart_metrics must default to false on reload");

// Local mode saves smart_metrics when checked.
smartMetricsField.checked = true;
formListeners.submit({ preventDefault() {} });
await new Promise((resolve) => setTimeout(resolve, 0));
await new Promise((resolve) => setTimeout(resolve, 0));
const smartSave = requests.filter(({ url, method }) => url === "api/config" && method === "POST").pop();
assert.equal(JSON.parse(smartSave.body).options.smart_metrics, true, "Local save must persist smart_metrics");
console.log("PASS: host process metrics are offered only where visibility is active, and its state is explained");

// --- Regression tests for #472 (AC1..AC5) ---
clearBackgroundTimers();
let fakeNow = 1_000_000;
const realDateNow = Date.now;
Date.now = () => fakeNow;
let nextFakeTimerId = 1;
const fakeTimers = new Map();
globalThis.setTimeout = (callback, delay = 0) => {
  const id = nextFakeTimerId++;
  fakeTimers.set(id, { callback, delay, fireAt: fakeNow + delay });
  return id;
};
globalThis.clearTimeout = (id) => {
  fakeTimers.delete(id);
};

async function bootFreshApp() {
  fakeTimers.clear();
  notice.textContent = "";
  notice.className = "";
  saveButton.disabled = false;
  saveRestartButton.disabled = false;
  reloadCount = 0;
  delete require.cache[appPath];
  require(appPath);
  await settle();
}

async function runNextFakeTimer() {
  const entries = Array.from(fakeTimers.entries()).sort((a, b) => a[1].fireAt - b[1].fireAt);
  if (entries.length === 0) return false;
  const [id, timer] = entries[0];
  fakeTimers.delete(id);
  fakeNow = Math.max(fakeNow, timer.fireAt);
  timer.callback();
  await settle();
  return true;
}

try {
  // #517: Replacement and clearing use the same Local token control.
  modeSelect.value = "local";
  configFixture = {
    options: { operation_mode: "local", loki_url: "https://logs.example/push" },
    secrets: { loki_password: true }, mode: "local", mode_configured: true, legacy_hybrid: false, restart_required: false,
  };
  await bootFreshApp();
  assert.equal(clearSecret.disabled, false, "#517: a stored Local token can be cleared");
  clearSecret.checked = true;
  secretField.value = "replacement-token";
  formListeners.input({ target: secretField });
  let postsBefore = configSaves().length;
  formListeners.submit({ preventDefault() {} });
  await settle();
  assert.equal(configSaves().length, postsBefore + 1);
  assert.equal(JSON.parse(configSaves().at(-1).body).secrets.loki_password, "replacement-token", "#517: a typed token must win over a checked clear box");

  clearSecret.checked = true;
  configFixture = { ...configFixture, secrets: { loki_password: false } };
  postsBefore = configSaves().length;
  formListeners.submit({ preventDefault() {} });
  await settle();
  assert.equal(configSaves().length, postsBefore + 1);
  assert.equal(JSON.parse(configSaves().at(-1).body).secrets.loki_password, "", "#517: clear with no typed token must remove a stored Local token");
  assert.equal(clearSecret.disabled, true, "#517: clear must be disabled when no token is stored");
  wizardListeners["back:click"]();
  wizardListeners["next:click"]();
  assert.equal(secretField.disabled, false, "#517: Local token entry must remain available");
  assert.equal(clearSecret.disabled, true, "#517: clear must stay disabled after returning to settings");
  assert.doesNotMatch(html, /data-clear-secret="gcloud_rw_api_key"/, "#517: Fleet must not offer to clear its required key");
  for (const name of ["loki_password", "prometheus_password", "tempo_password", "pyroscope_password"]) {
    const input = html.match(new RegExp(`<input\\b[^>]*\\bname="${name}"[^>]*>`))?.[0] ?? "";
    assert.match(input, /\bautocomplete="new-password"/, `#517: ${name} must be marked as a replacement credential`);
  }

  // AC1 & AC2: Save keeps server confirmation after config reload and displays
  // a persistent "saved changes are not running yet" notice while restart_required=true.
  configGetOverride = null;
  configFixture = {
    options: { operation_mode: "local", prometheus_url: "https://prom.example.net/api/prom/push" },
    secrets: {}, mode: "local", mode_configured: true, legacy_hybrid: false, restart_required: false,
  };
  statusFixture = {
    alloy_ready: true, alloy_healthy: true, safe_mode: false, manual_override: false,
    recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false },
  };
  await bootFreshApp();
  assert.equal(runtimeStatus.hidden, false, "healthy applied config must leave the empty live region mounted");
  assert.equal(runtimeStatus.textContent, "", "healthy applied config must not show a runtime warning");

  // An explicit connection test uses the unsaved form without saving or reloading it.
  const beforeConnectionTest = requests.length;
  secretField.value = "candidate-token";
  testConnectionsButton.click();
  await settle();
  const [connectionRequest] = requests.slice(beforeConnectionTest);
  assert.equal(requests.length, beforeConnectionTest + 1, "connection testing must neither save nor restart");
  assert.equal(connectionRequest.url, "api/test-connections");
  assert.equal(connectionRequest.method, "POST");
  assert.equal(JSON.parse(connectionRequest.body).options.operation_mode, "local");
  assert.equal(JSON.parse(connectionRequest.body).secrets.loki_password, "candidate-token");
  assert.equal(secretField.value, "candidate-token", "connection testing must preserve unsaved edits");
  assert.match(notice.textContent, /Loki: check the username and token\. Tempo: connection accepted\. Pyroscope: timed out\./);
  assert.equal(testConnectionsButton.disabled, false, "connection test button must unlock after results");
  secretField.value = "";

  // Hot reload can change component health even though startup polling stopped.
  const healthyStatus = statusFixture;
  const statusRequests = () => requests.filter(({ url }) => url === "api/status").length;
  restartOutcome = "reloaded";
  statusFixture = { ...healthyStatus, alloy_healthy: false, alloy_health_detail: "unhealthy components: loki.write" };
  saveAndRestart();
  await settle();
  assert.match(runtimeStatus.textContent, /unhealthy components: loki\.write/, "hot reload must show fresh runtime health");
  assert.equal(fakeTimers.size, 0, "hot reload must not start continuous health polling");

  const beforeFailedStatus = statusRequests();
  statusGetError = new Error("status unavailable");
  saveAndRestart();
  await settle();
  statusGetError = null;
  assert.equal(statusRequests(), beforeFailedStatus + 1, "hot reload must attempt to refresh runtime status");
  assert.equal(notice.className, "success", "a failed status refresh must not report a failed hot reload");
  assert.match(notice.textContent, /reloaded without restarting/);
  statusFixture = healthyStatus;
  await bootFreshApp();

  // Keyboard activation starts with focus on the action. Native disabling in
  // the fixture blurs it just as a browser would; a second event must not submit.
  for (const [label, button, activate, url, method] of [
    ["Preview", previewButton, previewSaved, "api/preview", "GET"],
    ["Test connections", testConnectionsButton, () => testConnectionsButton.click(), "api/test-connections", "POST"],
    ["Save", saveButton, () => formListeners.submit({ preventDefault() {} }), "api/config", "POST"],
    ["Save & apply", saveRestartButton, saveAndRestart, "api/apply", "POST"],
  ]) {
    const before = requests.length;
    button.focus();
    activate();
    activate();
    await settle();
    assert.equal(document.activeElement, button, `${label} must keep or restore focus after success`);
    assert.equal(requests.slice(before).filter((request) => request.url === url && request.method === method).length, 1,
      `${label} must ignore repeat activation while busy`);
  }

  // A completion must not move focus back if the operator has already tabbed on.
  previewButton.focus();
  previewSaved();
  configStepHeading.focus();
  await settle();
  assert.equal(document.activeElement, configStepHeading, "completion must not steal focus from another control");

  // Save changes; server now returns restart_required: true on reload.
  configFixture = {
    ...configFixture,
    restart_required: true,
  };
  formListeners.submit({ preventDefault() {} });
  await settle();
  assert.equal(notice.className, "success", "AC1: Save must retain success styling after config reload");
  assert.equal(notice.textContent, "saved", "AC1: Save must keep the server confirmation after config reload");
  assert.equal(runtimeStatus.hidden, false, "AC2: pending restart notice must show after Save");
  assert.match(runtimeStatus.textContent, /saved changes are not running yet/i, "AC2: must show saved changes are not running yet");

  // Reloading the page while restart_required=true must retain the banner.
  await bootFreshApp();
  assert.equal(runtimeStatus.hidden, false, "AC2: pending restart notice must survive page reload");
  assert.match(runtimeStatus.textContent, /saved changes are not running yet/i, "AC2: pending restart notice must persist across reload");

  // After a normal restart, restart_required=false clears the banner.
  configFixture = { ...configFixture, restart_required: false };
  await bootFreshApp();
  assert.equal(runtimeStatus.hidden, false, "clearing the pending restart notice must leave the live region mounted");
  assert.doesNotMatch(runtimeStatus.textContent, /saved changes are not running yet/i, "AC2: pending restart text must clear when restart_required is false");

  // AC3: Save & restart keeps buttons disabled and probes until restart_required=false.
  configFixture = { ...configFixture, restart_required: true };
  restartOutcome = "accepted";
  saveAndRestart();
  await settle();
  assert.equal(saveRestartButton.disabled, true, "AC3: Save & restart button must stay disabled while probing");
  assert.equal(saveButton.disabled, true, "AC3: Save button must stay disabled while probing");
  assert.equal(reloadCount, 0, "AC3: must not reload before restart completes");
  const beforeRepeatedActions = requests.length;
  saveAndRestart();
  formListeners.submit({ preventDefault() {} });
  previewSaved();
  testConnectionsButton.click();
  await settle();
  assert.equal(requests.length, beforeRepeatedActions, "actions must not issue requests while a restart probe owns the lock");

  // First probe still sees restart_required=true without outage -> keep waiting.
  assert.equal(await runNextFakeTimer(), true, "AC3: a recovery probe must be scheduled");
  assert.equal(reloadCount, 0, "AC3: must not reload while restart_required=true and no outage occurred");
  assert.equal(saveRestartButton.disabled, true, "AC3: buttons remain disabled between probes");

  // Container restarts normally and clears restart_required -> reload.
  configFixture = { ...configFixture, restart_required: false };
  assert.equal(await runNextFakeTimer(), true);
  assert.equal(reloadCount, 1, "AC3: must reload once restart_required becomes false");

  // AC3: Safe mode never clears restart_required, so reload happens when JSON returns after an observed outage.
  await bootFreshApp();
  configFixture = { ...configFixture, restart_required: true };
  statusFixture = {
    alloy_ready: false, alloy_healthy: false, safe_mode: true, manual_override: false,
    recovery_available: true, settings_readable: true, host_processes: { variant: false, active: false },
  };
  restartOutcome = "accepted";
  saveAndRestart();
  await settle();
  assert.equal(reloadCount, 0);

  // Probe 1: old container still up with restart_required=true, no outage yet.
  await runNextFakeTimer();
  assert.equal(reloadCount, 0, "AC3: safe mode must not reload before an outage is observed");

  // Probe 2: outage (502 non-JSON from ingress).
  configGetOverride = async () => ({
    ok: false,
    status: 502,
    headers: { get: () => "text/plain" },
    json: async () => { throw new SyntaxError("Unexpected token"); },
  });
  await runNextFakeTimer();
  assert.equal(reloadCount, 0, "AC3: must not reload during outage");
  assert.equal(saveRestartButton.disabled, true, "AC3: buttons remain disabled during outage");

  // Probe 3: new safe-mode container answers JSON (still restart_required=true) -> reload.
  configGetOverride = null;
  await runNextFakeTimer();
  assert.equal(reloadCount, 1, "AC3: must reload when JSON returns after an observed outage in safe mode");

  // AC3: Gateway 502 on POST api/restart itself counts as an observed outage.
  await bootFreshApp();
  restartOutcome = "gateway";
  saveAndRestart();
  await settle();
  await runNextFakeTimer();
  assert.equal(reloadCount, 1, "AC3: gateway 502 on restart + subsequent JSON response must reload");

  // AC4: After ~60s without recovery, buttons unlock with a pointer to App logs.
  statusFixture = {
    alloy_ready: true, alloy_healthy: true, safe_mode: false, manual_override: false,
    recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false },
  };
  await bootFreshApp();
  configGetOverride = async () => ({
    ok: false,
    status: 502,
    headers: { get: () => "text/plain" },
    json: async () => { throw new SyntaxError("Unexpected token"); },
  });
  const timeoutStart = fakeNow;
  restartOutcome = "accepted";
  saveAndRestart();
  await settle();
  let guard = 0;
  while (fakeTimers.size > 0 && guard < 300) {
    guard += 1;
    await runNextFakeTimer();
  }
  const elapsed = fakeNow - timeoutStart;
  assert.equal(reloadCount, 0, "AC4: must not reload on timeout");
  assert.equal(saveRestartButton.disabled, false, "AC4: Save & restart button must unlock after timeout");
  assert.equal(saveButton.disabled, false, "AC4: Save button must unlock after timeout");
  assert.equal(notice.className, "error", "AC4: timeout must report an error notice");
  assert.match(notice.textContent, /App logs/i, "AC4: timeout notice must point to the App logs");
  assert.ok(elapsed >= 55_000 && elapsed <= 65_000, `AC4: timeout must occur around 60s (got ${elapsed}ms)`);
  configGetOverride = null;

  // AC4: Refused restart shows its error and unlocks immediately.
  await bootFreshApp();
  restartOutcome = "rejected";
  saveAndRestart();
  await settle();
  assert.equal(notice.className, "error", "AC4: refused restart must show error");
  assert.match(notice.textContent, /Supervisor returned 400 Bad Request/, "AC4: refused restart must show server message");
  assert.equal(saveRestartButton.disabled, false, "AC4: refused restart must unlock Save & restart immediately");
  assert.equal(saveButton.disabled, false, "AC4: refused restart must unlock Save immediately");
  assert.equal(fakeTimers.size, 0, "AC4: refused restart must not leave probe timers scheduled");

  // Isolate the first health warning from the previous case's pending restart.
  // bootFreshApp reloads the script, not the persisted configuration fixture.
  configFixture = { ...configFixture, restart_required: false };
  // An unhealthy running Alloy shows component types as text, not markup.
  statusFixture = { alloy_ready: true, alloy_healthy: false, alloy_health_detail: "unhealthy components: loki.write, <prometheus.remote_write>" };
  let warningText = "";
  let warningWrites = 0;
  Object.defineProperty(runtimeStatus, "textContent", {
    configurable: true,
    get() { return warningText; },
    set(value) { warningText = value; warningWrites += 1; },
  });
  await bootFreshApp();
  assert.match(runtimeStatus.textContent, /unhealthy components: loki\.write, <prometheus\.remote_write>/, "unhealthy banner must show upstream component types as text");
  assert.equal(warningWrites, 1, "the first warning must write to the existing region once");
  assert.equal(runtimeStatus.hidden, false, "the first warning must use the mounted region");
  await runNextFakeTimer();
  assert.equal(warningWrites, 1, "an unchanged warning must not write to the live region again");
  delete runtimeStatus.textContent;
  runtimeStatus.textContent = warningText;
  statusFixture = { ...statusFixture, alloy_health_detail: "  " };
  await runNextFakeTimer();
  assert.equal(runtimeStatus.textContent, "Alloy has started but one or more components are unhealthy.", "empty health detail must show the generic warning");

  // AC5: Not-ready status re-polls in local, Fleet, legacy-hybrid, manual override and safe mode,
  // never discards unsaved edits, and rewrites #runtime-status only when text changes.
  const ac5Modes = [
    {
      name: "local",
      config: { options: { operation_mode: "local", prometheus_url: "https://prom.example.net/api/prom/push" }, secrets: {}, mode: "local", mode_configured: true, legacy_hybrid: false, restart_required: false },
      status: { alloy_ready: false, alloy_healthy: false, safe_mode: false, manual_override: false, recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false } },
    },
    {
      name: "fleet",
      config: { options: { operation_mode: "fleet", fleet_url: "https://fleet.example.net", fleet_username: "123" }, secrets: { gcloud_rw_api_key: true }, mode: "fleet", mode_configured: true, legacy_hybrid: false, restart_required: false },
      status: { alloy_ready: false, alloy_healthy: false, safe_mode: false, manual_override: false, recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false } },
    },
    {
      name: "legacy-hybrid",
      config: { options: { fleet_url: "https://fleet.example.net", loki_url: "https://loki.example.net" }, secrets: {}, mode: "legacy-hybrid", mode_configured: false, legacy_hybrid: true, restart_required: false },
      status: { alloy_ready: false, alloy_healthy: false, safe_mode: false, manual_override: false, recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false } },
    },
    {
      name: "manual",
      config: { options: { manual_config_enabled: true, manual_config: "logging {}" }, secrets: {}, mode: "local", mode_configured: false, legacy_hybrid: false, restart_required: false },
      status: { alloy_ready: false, alloy_healthy: false, safe_mode: false, manual_override: true, recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false } },
    },
    {
      name: "safe",
      config: { options: { operation_mode: "local", prometheus_url: "https://prom.example.net/api/prom/push" }, secrets: {}, mode: "local", mode_configured: true, legacy_hybrid: false, restart_required: false },
      status: { alloy_ready: false, alloy_healthy: false, safe_mode: true, manual_override: false, recovery_available: true, settings_readable: true, host_processes: { variant: false, active: false } },
    },
  ];

  for (const scenario of ac5Modes) {
    configFixture = scenario.config;
    statusFixture = { ...scenario.status };
    await bootFreshApp();
    assert.ok(fakeTimers.size > 0, `AC5: not-ready status must schedule re-poll in ${scenario.name} mode`);

    // Make an unsaved edit and verify repeated polls do not discard it.
    additionalArgsField.value = `--unsaved-${scenario.name}`;
    formListeners.input({ target: additionalArgsField });

    let statusWrites = 0;
    let currentStatusText = runtimeStatus.textContent;
    Object.defineProperty(runtimeStatus, "textContent", {
      configurable: true,
      get() { return currentStatusText; },
      set(val) {
        statusWrites += 1;
        currentStatusText = val;
      },
    });

    // Two polls with unchanged not-ready status: must re-poll and perform 0 textContent writes.
    await runNextFakeTimer();
    assert.ok(fakeTimers.size > 0, `AC5: must keep polling while not ready in ${scenario.name} mode`);
    await runNextFakeTimer();
    assert.ok(fakeTimers.size > 0, `AC5: must keep polling across repeated not-ready responses in ${scenario.name} mode`);
    assert.equal(statusWrites, 0, `AC5: #runtime-status must not be rewritten when text is unchanged (${scenario.name})`);
    assert.equal(additionalArgsField.value, `--unsaved-${scenario.name}`, `AC5: polling must not discard unsaved edits (${scenario.name})`);

    // Transition to ready + healthy -> updates #runtime-status once and stops polling (and keeps unsaved edit + wizard step).
    statusFixture = { ...scenario.status, alloy_ready: true, alloy_healthy: true };
    await runNextFakeTimer();
    assert.equal(statusWrites, 1, `AC5: #runtime-status must update once when status text changes (${scenario.name})`);
    assert.equal(fakeTimers.size, 0, `AC5: polling must stop once ready and healthy (${scenario.name})`);
    assert.equal(additionalArgsField.value, `--unsaved-${scenario.name}`, `AC5: ready transition must preserve unsaved edits (${scenario.name})`);
    if (scenario.name === "fleet") {
      assert.equal(configHeading.hidden, false, "AC5: Fleet ready transition must not leave config step while unsaved edits exist");
    }

    delete runtimeStatus.textContent;
    runtimeStatus.textContent = currentStatusText;
  }

  console.log("PASS: AC1..AC5 save confirmation, pending restart, reconnect polling, and status polling verified");

  // --- Regression tests for #475 (AC1..AC3) ---
  assert.match(html, /<div id="notice"[^>]*tabindex="-1"/, "AC1: #notice must be programmatically focusable with tabindex=-1");
  assert.match(css, /#notice\.error\s*\{[^}]*white-space:\s*pre-wrap/, "AC3: #notice.error must preserve line breaks with white-space: pre-wrap");
  assert.match(css, /#notice\.error\s*\{[^}]*font-family:[^;}]*monospace/, "AC3: #notice.error must use a monospace font");

  const sentinelActiveElement = { tagName: "BODY" };

  // AC2: Error from initial page load must not move focus or scroll to #notice.
  configFixture = null;
  statusFixture = {
    alloy_ready: true, alloy_healthy: true, safe_mode: false, manual_override: false,
    recovery_available: false, settings_readable: false, host_processes: { variant: false, active: false },
  };
  configGetOverride = async () => ({
    ok: false,
    status: 502,
    json: async () => ({ ok: false, message: "Saved settings cannot be read" }),
  });
  configPostOverride = null;
  noticeScrolls.length = 0;
  noticeFocuses.length = 0;
  globalThis.document.activeElement = sentinelActiveElement;
  await bootFreshApp();
  assert.equal(notice.className, "error", "AC2: initial load failure must still show error notice");
  assert.equal(globalThis.document.activeElement, sentinelActiveElement, "AC2: initial load error must not move focus");
  assert.equal(noticeFocuses.length, 0, "AC2: initial load error must not call notice.focus");
  assert.equal(noticeScrolls.length, 0, "AC2: initial load error must not scroll to notice");

  // AC1: Rejected Save or Save & restart scrolls notice into view and focuses it
  // across local, Fleet, manual override, and legacy-hybrid choosing a mode.
  configGetOverride = null;
  statusFixture = {
    alloy_ready: true, alloy_healthy: true, safe_mode: false, manual_override: false,
    recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false },
  };
  const rejectedSaveCases = [
    {
      name: "local",
      config: { options: { operation_mode: "local", loki_url: "https://logs.example/push" }, secrets: {}, mode: "local", mode_configured: true, legacy_hybrid: false, restart_required: false },
      chooseMode: false,
      restart: false,
      message: "Loki push endpoint is not a valid HTTP(S) URL",
    },
    {
      name: "fleet",
      config: { options: { operation_mode: "fleet", fleet_url: "https://fleet.example", fleet_username: "123" }, secrets: { gcloud_rw_api_key: true }, mode: "fleet", mode_configured: true, legacy_hybrid: false, restart_required: false },
      chooseMode: false,
      restart: true,
      message: "Collector attributes entries must use non-empty key=value pairs",
    },
    {
      name: "manual",
      config: { options: { manual_config_enabled: true, manual_config: "INVALID" }, secrets: {}, mode: "local", mode_configured: false, legacy_hybrid: false, restart_required: false },
      chooseMode: false,
      restart: false,
      message: "Alloy rejected candidate:\nError: /tmp/config.alloy:1:1: unexpected identifier",
    },
    {
      name: "legacy-hybrid",
      config: { options: { fleet_url: "https://fleet.example", loki_url: "https://logs.example/push" }, secrets: {}, mode: "legacy-hybrid", mode_configured: false, legacy_hybrid: true, restart_required: false },
      chooseMode: true,
      restart: true,
      message: "Loki push endpoint is not a valid HTTP(S) URL",
    },
  ];

  for (const tc of rejectedSaveCases) {
    configFixture = tc.config;
    configPostOverride = async () => ({
      ok: false,
      status: 400,
      json: async () => ({ ok: false, message: tc.message }),
    });
    await bootFreshApp();
    if (tc.chooseMode) {
      assert.equal(modeStep.hidden, false, "AC1: legacy-hybrid user must start on mode selection");
      modeSelect.value = "local";
      modeSelect.checked = true;
      modeListeners.change();
      wizardListeners["next:click"]();
      assert.equal(configHeading.hidden, false, "AC1: choosing a mode must advance legacy-hybrid user to config step");
    }
    noticeScrolls.length = 0;
    noticeFocuses.length = 0;
    globalThis.document.activeElement = tc.restart ? saveRestartButton : saveButton;
    if (tc.restart) {
      saveAndRestart();
    } else {
      formListeners.submit({ preventDefault() {} });
    }
    await settle();
    assert.equal(notice.className, "error", `AC1 (${tc.name}): rejected save must display error notice`);
    assert.equal(notice.textContent, tc.message, `AC1 (${tc.name}): notice must preserve exact error message`);
    assert.equal(globalThis.document.activeElement, notice, `AC1 (${tc.name}): notice must receive focus after rejected save`);
    assert.ok(noticeFocuses.length >= 1, `AC1 (${tc.name}): notice.focus must be called`);
    assert.ok(noticeScrolls.length >= 1, `AC1 (${tc.name}): notice.scrollIntoView must be called`);
  }
  configPostOverride = null;

  console.log("PASS: #475 notice focus, scroll, and initial-load non-focus verified");

  // --- Regression tests for #476 (AC1..AC3) ---
  const resetHeadingFocusCounts = () => {
    modeStepHeadingFocuses = 0;
    configStepHeadingFocuses = 0;
    starterStepHeadingFocuses = 0;
  };

  // AC2: Initial load (unconfigured -> mode step) does not move focus.
  configGetOverride = null;
  configPostOverride = null;
  configFixture = {
    options: {}, secrets: {}, mode: "", mode_configured: false, legacy_hybrid: false, restart_required: false,
  };
  statusFixture = {
    alloy_ready: false, alloy_healthy: false, safe_mode: false, manual_override: false,
    recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false },
  };
  resetHeadingFocusCounts();
  globalThis.document.activeElement = sentinelActiveElement;
  await bootFreshApp();
  assert.equal(modeStep.hidden, false, "AC2: unconfigured initial load opens mode step");
  assert.equal(globalThis.document.activeElement, sentinelActiveElement, "AC2: initial load must not move focus");
  assert.equal(modeStepHeadingFocuses, 0, "AC2: initial load must not focus mode heading");

  // AC1 + AC3: Continue with no mode selected focuses error notice, not step heading.
  wizardListeners["next:click"]();
  assert.equal(modeStep.hidden, false, "AC1: Continue without mode must remain on mode step");
  assert.equal(globalThis.document.activeElement, notice, "AC1: Continue without mode must focus error notice");
  assert.equal(configStepHeadingFocuses, 0, "AC1: Continue without mode must not focus config heading");

  // AC1 + AC3: Continue in Local mode focuses config step heading.
  modeSelect.value = "local";
  modeSelect.checked = true;
  modeListeners.change();
  resetHeadingFocusCounts();
  globalThis.document.activeElement = wizardModeNext;
  wizardListeners["next:click"]();
  assert.equal(configHeading.hidden, false, "AC1 (local): Continue must open config step");
  assert.equal(globalThis.document.activeElement, configStepHeading, "AC1/AC3 (local): Continue must focus config step heading");
  assert.equal(configStepHeadingFocuses, 1, "AC1 (local): config step heading must be focused once");

  // AC1 + AC3: Change operation mode focuses mode step heading.
  resetHeadingFocusCounts();
  globalThis.document.activeElement = wizardModeBack;
  wizardListeners["back:click"]();
  assert.equal(modeStep.hidden, false, "AC1: Change operation mode must open mode step");
  assert.equal(globalThis.document.activeElement, modeStepHeading, "AC1: Change operation mode must focus mode step heading");
  assert.equal(modeStepHeadingFocuses, 1, "AC1: mode step heading must be focused once");

  // AC1 + AC3: Continue in Fleet mode focuses config step heading.
  modeSelect.value = "fleet";
  modeSelect.checked = true;
  modeListeners.change();
  resetHeadingFocusCounts();
  globalThis.document.activeElement = wizardModeNext;
  wizardListeners["next:click"]();
  assert.equal(configHeading.hidden, false, "AC1 (fleet): Continue must open config step");
  assert.equal(globalThis.document.activeElement, configStepHeading, "AC1/AC3 (fleet): Continue must focus config step heading");
  assert.equal(configStepHeadingFocuses, 1, "AC1 (fleet): config step heading must be focused once");

  const savedFleetConfig = {
    options: { operation_mode: "fleet", fleet_url: "https://fleet.example", fleet_username: "123" },
    secrets: { gcloud_rw_api_key: true }, mode: "fleet", mode_configured: true, legacy_hybrid: false, restart_required: false,
  };
  // AC2: Reload after Save (without restart) must not move focus to a step heading.
  // The GET after a successful POST reads the saved mode, not the unconfigured boot fixture.
  fleetUrlField.value = savedFleetConfig.options.fleet_url;
  fleetUsernameField.value = savedFleetConfig.options.fleet_username;
  configPostOverride = async () => {
    configFixture = { ...savedFleetConfig, restart_required: true };
    return { ok: true, json: async () => ({ message: "saved" }) };
  };
  const savesBeforeFocusCheck = configSaves().length;
  resetHeadingFocusCounts();
  globalThis.document.activeElement = saveButton;
  formListeners.submit({ preventDefault() {} });
  await settle();
  configPostOverride = null;
  assert.equal(configSaves().length, savesBeforeFocusCheck + 1, "AC2: Save must submit the configuration");
  assert.equal(JSON.parse(configSaves().at(-1).body).options.operation_mode, "fleet", "AC2: Save must submit the selected mode");
  assert.equal(globalThis.document.activeElement, saveButton, "AC2: reload after Save must not move focus to step heading");
  assert.equal(configStepHeadingFocuses, 0, "AC2: reload after Save must not call config heading focus");
  assert.equal(modeStepHeadingFocuses, 0, "AC2: reload after Save must not call mode heading focus");

  // #520: A normal visit opens Fleet settings. Only this page's Save & restart opens the starter once.
  configFixture = savedFleetConfig;
  statusFixture = {
    alloy_ready: true, alloy_healthy: true, safe_mode: false, manual_override: false,
    recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false },
  };
  resetHeadingFocusCounts();
  globalThis.document.activeElement = sentinelActiveElement;
  await bootFreshApp();
  assert.equal(configHeading.hidden, false, "#520: a plain healthy Fleet load must stay on settings");
  assert.equal(fleetStarterForm.hidden, true, "#520: a plain Fleet load must not open the starter");
  assert.equal(wizardStarterReopen.hidden, false, "#520: a plain Fleet load must offer the starter button");

  restartOutcome = "accepted";
  saveAndRestart();
  await settle();
  assert.equal(await runNextFakeTimer(), true, "#520: Save & restart must probe for recovery");
  assert.equal(reloadCount, 1, "#520: the reconnect must reload the page");
  statusFixture = { ...statusFixture, alloy_ready: false, alloy_healthy: false };
  await bootFreshApp();
  assert.equal(fleetStarterForm.hidden, true, "#520: the starter must wait until Alloy is healthy");
  statusFixture = { ...statusFixture, alloy_ready: true, alloy_healthy: true };
  assert.equal(await runNextFakeTimer(), true, "#520: the reload must poll for health");
  assert.equal(fleetStarterForm.hidden, false, "#520: the reload after Save & restart must open the starter once healthy");
  assert.equal(globalThis.document.activeElement, sentinelActiveElement, "AC2: automatic starter transition must not move focus");
  assert.equal(starterStepHeadingFocuses, 0, "AC2: automatic starter transition must not focus starter heading");

  resetHeadingFocusCounts();
  globalThis.document.activeElement = wizardStarterBack;
  wizardListeners["starterBack:click"]();
  assert.equal(fleetStarterForm.hidden, true, "AC1/AC3: Back to Fleet settings must leave starter step");
  assert.equal(configHeading.hidden, false, "AC1/AC3: Back to Fleet settings must open config step");
  assert.equal(globalThis.document.activeElement, configStepHeading, "AC1/AC3: Back to Fleet settings must focus config step heading");
  assert.equal(configStepHeadingFocuses, 1, "AC1/AC3: Back to Fleet settings must focus config heading once");

  await bootFreshApp();
  assert.equal(configHeading.hidden, false, "#520: another reload must stay on Fleet settings");
  assert.equal(fleetStarterForm.hidden, true, "#520: the restart must not open the starter more than once");

  restartOutcome = "reloaded";
  saveRestartButton.focus();
  saveAndRestart();
  await settle();
  assert.equal(fleetStarterForm.hidden, false, "a healthy Fleet hot reload must open the starter");
  assert.equal(document.activeElement, starterStepHeading, "if hot apply hides its button, focus must follow to the Fleet starter heading");

  // AC3: legacy-hybrid choosing a mode and clicking Continue focuses config step heading.
  configFixture = {
    options: { fleet_url: "https://fleet.example", loki_url: "https://logs.example/push" },
    secrets: {}, mode: "legacy-hybrid", mode_configured: false, legacy_hybrid: true, restart_required: false,
  };
  resetHeadingFocusCounts();
  globalThis.document.activeElement = sentinelActiveElement;
  await bootFreshApp();
  assert.equal(modeStep.hidden, false, "AC3 (legacy-hybrid): initial load opens mode step");
  assert.equal(globalThis.document.activeElement, sentinelActiveElement, "AC2 (legacy-hybrid): initial load must not move focus");
  modeSelect.value = "local";
  modeSelect.checked = true;
  modeListeners.change();
  globalThis.document.activeElement = wizardModeNext;
  wizardListeners["next:click"]();
  assert.equal(configHeading.hidden, false, "AC3 (legacy-hybrid): Continue must open config step");
  assert.equal(globalThis.document.activeElement, configStepHeading, "AC3 (legacy-hybrid): Continue must focus config step heading");
  assert.equal(configStepHeadingFocuses, 1, "AC3 (legacy-hybrid): config step heading must be focused once");

  // AC3: Leaving manual override via Change operation mode -> Continue focuses headings on each click.
  configFixture = {
    options: { manual_config_enabled: true, manual_config: "logging {}" },
    secrets: {}, mode: "local", mode_configured: false, legacy_hybrid: false, restart_required: false,
  };
  resetHeadingFocusCounts();
  globalThis.document.activeElement = sentinelActiveElement;
  await bootFreshApp();
  assert.equal(configHeading.hidden, false, "AC2 (manual): initial load opens config step");
  assert.equal(globalThis.document.activeElement, sentinelActiveElement, "AC2 (manual): initial load must not move focus");
  globalThis.document.activeElement = wizardModeBack;
  wizardListeners["back:click"]();
  assert.equal(modeStep.hidden, false, "AC3 (manual): Change operation mode opens mode step");
  assert.equal(globalThis.document.activeElement, modeStepHeading, "AC3 (manual): Change operation mode must focus mode step heading");
  modeSelect.value = "local";
  modeSelect.checked = true;
  wizardListeners["next:click"]();
  assert.equal(manualToggle.checked, false, "AC3 (manual): Continue must leave manual override");
  assert.equal(configHeading.hidden, false, "AC3 (manual): Continue must open config step");
  assert.equal(globalThis.document.activeElement, configStepHeading, "AC3 (manual): Continue leaving manual override must focus config step heading");
  assert.equal(configStepHeadingFocuses, 1, "AC3 (manual): config step heading must be focused once");

  // #518: Unticking the override itself must also leave a manual-only configuration.
  await bootFreshApp();
  assert.equal(manualToggle.checked, true, "#518: load a manual-only configuration before exiting it");
  manualToggle.checked = false;
  manualListeners.change();
  assert.equal(modeStep.hidden, false, "#518: turning off a manual-only override must show mode selection");
  assert.equal(configHeading.hidden, true, "#518: don't leave a blank settings step after disabling the override");
  assert.equal(modeSelect.disabled, false, "#518: the mode choices must be usable after disabling the override");
  assert.equal(globalThis.document.activeElement, modeStepHeading, "#518: moving to mode selection must focus its heading");

  const manualNotice = html.match(/id="manual-config-panel"[^>]*>\s*<aside>([^]*?)<\/aside>/)?.[1] ?? "";
  for (const name of ["LOKI_PASSWORD", "PROMETHEUS_PASSWORD", "TEMPO_PASSWORD", "PYROSCOPE_PASSWORD", "GCLOUD_RW_API_KEY"]) {
    assert.match(manualNotice, new RegExp(`\\b${name}\\b`), `#518: the manual override notice must name ${name}`);
  }

  // AC1: Step headings in HTML must have tabindex="-1" so programmatic focus works.
  assert.match(html, /data-wizard-step="mode"[\s\S]*?<h2\b[^>]*\btabindex="-1"/, "AC1: mode step heading must have tabindex=-1");
  assert.match(html, /data-wizard-step="config"[\s\S]*?<h2\b[^>]*\btabindex="-1"/, "AC1: config step heading must have tabindex=-1");
  assert.match(html, /data-wizard-step="starter"[\s\S]*?<h2\b[^>]*\btabindex="-1"/, "AC1: starter step heading must have tabindex=-1");

  console.log("PASS: #476 wizard step heading focus on user-driven transitions verified");

  // --- Tests for #474 (AC1..AC4) ---
  // AC1: All starter signal defaults and changes reach /api/fleet-reference.
  starterSmartMetricsField.checked = false;
  modeSelect.value = "fleet";
  configFixture = {
    options: { operation_mode: "fleet", fleet_url: "https://fleet.example", fleet_username: "123" },
    secrets: { gcloud_rw_api_key: true }, mode: "fleet", mode_configured: true, legacy_hybrid: false, restart_required: false,
  };
  statusFixture = {
    alloy_ready: true, alloy_healthy: true, safe_mode: false, manual_override: false,
    recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false },
  };
  await bootFreshApp();
  assert.equal(wizardStarterReopen.hidden, false, "AC1: Fleet starter is available when applied, ready, and healthy");
  wizardListeners["starterReopen:click"]();
  assert.equal(fleetStarterForm.hidden, false, "AC1: Fleet starter opens from settings");

  const refCountBefore = requests.filter(({ url, method }) => url === "api/fleet-reference" && method === "POST").length;
  generateFleetReference();
  await settle();
  const fleetRefDefaultReq = requests.filter(({ url, method }) => url === "api/fleet-reference" && method === "POST");
  assert.equal(fleetRefDefaultReq.length, refCountBefore + 1);
  const defaultSel = JSON.parse(fleetRefDefaultReq.at(-1).body).selection;
  assert.deepEqual(
    {
      host_metrics: defaultSel.host_metrics,
      homeassistant_metrics: defaultSel.homeassistant_metrics,
      alloy_metrics: defaultSel.alloy_metrics,
      smart_metrics: defaultSel.smart_metrics,
      logs_system: defaultSel.logs_system,
      logs_homeassistant: defaultSel.logs_homeassistant,
      logs_addons: defaultSel.logs_addons,
      traces_enabled: defaultSel.traces_enabled,
      alloy_profiling: defaultSel.alloy_profiling,
    },
    {
      host_metrics: true,
      homeassistant_metrics: false,
      alloy_metrics: true,
      smart_metrics: false,
      logs_system: true,
      logs_homeassistant: true,
      logs_addons: true,
      traces_enabled: false,
      alloy_profiling: false,
    },
    "AC1: starter defaults must match Local signal defaults",
  );

  // Toggle new signals and verify AC4 (starter edits do not dirty config) + AC1 payload.
  starterHomeAssistantMetricsField.checked = true;
  formListeners.change({ target: starterHomeAssistantMetricsField });
  starterAlloyMetricsField.checked = false;
  formListeners.change({ target: starterAlloyMetricsField });
  starterLogsSystemField.checked = false;
  formListeners.change({ target: starterLogsSystemField });
  starterLogsAddonsField.checked = false;
  formListeners.change({ target: starterLogsAddonsField });
  generateFleetReference();
  await settle();
  const updatedSel = JSON.parse(requests.filter(({ url, method }) => url === "api/fleet-reference" && method === "POST").at(-1).body).selection;
  assert.equal(updatedSel.homeassistant_metrics, true, "AC1: homeassistant_metrics toggle must reach /api/fleet-reference");
  assert.equal(updatedSel.alloy_metrics, false, "AC1: alloy_metrics toggle must reach /api/fleet-reference");
  assert.equal(updatedSel.logs_system, false, "AC1: logs_system toggle must reach /api/fleet-reference");
  assert.equal(updatedSel.logs_addons, false, "AC1: logs_addons toggle must reach /api/fleet-reference");

  // AC2 & AC4: Returning to Fleet settings shows reopen button; clicking reopens without reload and focuses starter heading.
  wizardListeners["starterBack:click"]();
  assert.equal(fleetStarterForm.hidden, true, "AC2: Back to Fleet settings leaves starter step");
  assert.equal(configHeading.hidden, false, "AC2: Back to Fleet settings shows config step");
  assert.equal(wizardStarterReopen.hidden, false, "AC2/AC4: reopen button must show when applied Fleet config is ready, healthy, not safe mode, and starter-only edits happened");

  resetHeadingFocusCounts();
  reloadCount = 0;
  globalThis.document.activeElement = wizardStarterReopen;
  wizardListeners["starterReopen:click"]();
  assert.equal(reloadCount, 0, "AC2: reopening starter must not reload the page");
  assert.equal(fleetStarterForm.hidden, false, "AC2: clicking reopen button must show starter step");
  assert.equal(configHeading.hidden, true, "AC2: clicking reopen button must hide config step");
  assert.equal(globalThis.document.activeElement, starterStepHeading, "AC2/#476: reopening starter must focus starter step heading");
  assert.equal(starterStepHeadingFocuses, 1, "AC2/#476: starter step heading must be focused once");

  // AC2: Unsaved edit in Fleet settings hides reopen button immediately and blocks reopen.
  wizardListeners["starterBack:click"]();
  assert.equal(wizardStarterReopen.hidden, false);
  fleetUrlField.value = "https://fleet-edited.example";
  formListeners.input({ target: fleetUrlField });
  assert.equal(wizardStarterReopen.hidden, true, "AC2: unsaved edit must hide reopen button");
  wizardListeners["starterReopen:click"]();
  assert.equal(fleetStarterForm.hidden, true, "AC2: reopen click while dirty must not open starter");

  // AC2: Save without restart sets restart_required=true and keeps reopen button hidden.
  configFixture = { ...configFixture, restart_required: true };
  formListeners.submit({ preventDefault() {} });
  await settle();
  assert.equal(wizardStarterReopen.hidden, true, "AC2: Save without restart must hide reopen button");

  // AC2: Negative visibility conditions for reopen button.
  const negativeCases = [
    {
      label: "restart_required true",
      config: { options: { operation_mode: "fleet", fleet_url: "https://fleet.example", fleet_username: "123" }, secrets: { gcloud_rw_api_key: true }, mode: "fleet", mode_configured: true, legacy_hybrid: false, restart_required: true },
      status: { alloy_ready: true, alloy_healthy: true, safe_mode: false, manual_override: false, recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false } },
    },
    {
      label: "alloy not ready",
      config: { options: { operation_mode: "fleet", fleet_url: "https://fleet.example", fleet_username: "123" }, secrets: { gcloud_rw_api_key: true }, mode: "fleet", mode_configured: true, legacy_hybrid: false, restart_required: false },
      status: { alloy_ready: false, alloy_healthy: false, safe_mode: false, manual_override: false, recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false } },
    },
    {
      label: "alloy ready but unhealthy",
      config: { options: { operation_mode: "fleet", fleet_url: "https://fleet.example", fleet_username: "123" }, secrets: { gcloud_rw_api_key: true }, mode: "fleet", mode_configured: true, legacy_hybrid: false, restart_required: false },
      status: { alloy_ready: true, alloy_healthy: false, safe_mode: false, manual_override: false, recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false } },
    },
    {
      label: "safe mode on",
      config: { options: { operation_mode: "fleet", fleet_url: "https://fleet.example", fleet_username: "123" }, secrets: { gcloud_rw_api_key: true }, mode: "fleet", mode_configured: true, legacy_hybrid: false, restart_required: false },
      status: { alloy_ready: true, alloy_healthy: true, safe_mode: true, manual_override: false, recovery_available: true, settings_readable: true, host_processes: { variant: false, active: false } },
    },
    {
      label: "local mode",
      config: { options: { operation_mode: "local", prometheus_url: "https://prom.example/api/prom/push" }, secrets: {}, mode: "local", mode_configured: true, legacy_hybrid: false, restart_required: false },
      status: { alloy_ready: true, alloy_healthy: true, safe_mode: false, manual_override: false, recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false } },
    },
    {
      label: "manual override with fleet operation_mode",
      config: { options: { operation_mode: "fleet", manual_config_enabled: true, manual_config: "logging {}" }, secrets: {}, mode: "fleet", mode_configured: true, legacy_hybrid: false, restart_required: false },
      status: { alloy_ready: true, alloy_healthy: true, safe_mode: false, manual_override: true, recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false } },
    },
  ];
  for (const nc of negativeCases) {
    modeSelect.value = nc.config.mode === "local" ? "local" : "fleet";
    configFixture = nc.config;
    statusFixture = nc.status;
    await bootFreshApp();
    assert.equal(wizardStarterReopen.hidden, true, `AC2: reopen button must stay hidden when ${nc.label}`);
  }

  // AC4: Leaving manual override (when stored mode was fleet) without saving still does not expose reopen button.
  modeSelect.value = "fleet";
  wizardListeners["back:click"]();
  modeSelect.checked = true;
  wizardListeners["next:click"]();
  assert.equal(wizardStarterReopen.hidden, true, "AC2/AC4: unsaved exit from manual override must not expose reopen button");

  // AC4: Starter edits never leak into saved api/config payload.
  modeSelect.value = "local";
  configFixture = {
    options: { operation_mode: "local", prometheus_url: "https://prom.example/api/prom/push" },
    secrets: {}, mode: "local", mode_configured: true, legacy_hybrid: false, restart_required: false,
  };
  await bootFreshApp();
  starterHomeAssistantMetricsField.checked = true;
  starterLogsSystemField.checked = false;
  formListeners.submit({ preventDefault() {} });
  await settle();
  const localSaveAfterStarter = requests.filter(({ url, method }) => url === "api/config" && method === "POST").at(-1);
  const localSavedOpts = JSON.parse(localSaveAfterStarter.body).options;
  assert.ok(!("logs_system" in localSavedOpts), "AC4: starter-only fields must not be serialized into Local save");
  assert.ok(!("homeassistant_metrics" in localSavedOpts), "AC4: starter-only fields must not be serialized into Local save");

  console.log("PASS: #474 starter signals, reopen button, step headings, and isolation verified");

  // --- Tests for #465 (live_debugging in Fleet and Local modes, off by default, absent from starter) ---
  modeSelect.value = "fleet";
  configFixture = {
    options: { operation_mode: "fleet", fleet_url: "https://fleet.example", fleet_username: "123" },
    secrets: { gcloud_rw_api_key: true }, mode: "fleet", mode_configured: true, legacy_hybrid: false, restart_required: false,
  };
  statusFixture = {
    alloy_ready: false, alloy_healthy: false, safe_mode: false, manual_override: false,
    recovery_available: false, settings_readable: true, host_processes: { variant: false, active: false },
  };
  await bootFreshApp();
  assert.equal(liveDebuggingField.disabled, false, "#465: live_debugging must be enabled in Fleet mode");
  assert.equal(liveDebuggingField.checked, false, "#465: live_debugging must default to false");
  liveDebuggingField.checked = true;
  formListeners.submit({ preventDefault() {} });
  await settle();
  const fleetLiveSave = requests.filter(({ url, method }) => url === "api/config" && method === "POST").at(-1);
  assert.equal(JSON.parse(fleetLiveSave.body).options.live_debugging, true, "#465: Fleet save must persist live_debugging");

  modeSelect.value = "local";
  configFixture = {
    options: { operation_mode: "local", prometheus_url: "https://prom.example/api/prom/push", live_debugging: true },
    secrets: {}, mode: "local", mode_configured: true, legacy_hybrid: false, restart_required: false,
  };
  await bootFreshApp();
  assert.equal(liveDebuggingField.disabled, false, "#465: live_debugging must be enabled in Local mode");
  assert.equal(liveDebuggingField.checked, true, "#465: stored live_debugging=true must populate checkbox");
  liveDebuggingField.checked = false;
  formListeners.submit({ preventDefault() {} });
  await settle();
  const localLiveSave = requests.filter(({ url, method }) => url === "api/config" && method === "POST").at(-1);
  assert.equal(JSON.parse(localLiveSave.body).options.live_debugging, false, "#465: Local save must persist live_debugging=false");

  console.log("PASS: #465 live_debugging toggle visibility, default, and Fleet/Local persistence verified");

  // --- Tests for #479 (AC1..AC3: help aria-describedby, mode card mark, aria-current) ---
  assert.match(html, /<a\b[^>]*class="active"[^>]*href="\.\/"[^>]*aria-current="page"[^>]*>Configuration<\/a>/, "#479 AC3: Configuration nav link must carry aria-current=\"page\"");
  const modeCardLabels = Array.from(html.matchAll(/<label\b[^>]*for="operation_mode[^"]*"[^>]*>[\s\S]*?<\/label>/g)).map((m) => m[0]);
  assert.equal(modeCardLabels.length, 2, "#479 AC2: both mode cards must be present");
  for (const labelHtml of modeCardLabels) {
    assert.match(labelHtml, /<span class="mode-check" aria-hidden="true">[^<]+<\/span>/, "#479 AC2: each mode card label must carry a non-colour mark");
  }

  // Every label + .help in index.html must resolve to a control via either `for` or a nested input.
  const labelHelpPairs = Array.from(html.matchAll(/<label\b([^>]*)>([\s\S]*?)<\/label>\s*<p class="help">/g));
  assert.ok(labelHelpPairs.length >= 40, `#479 AC1: expected >=40 label + .help pairs in index.html (got ${labelHelpPairs.length})`);
  for (const [, attrs, inner] of labelHelpPairs) {
    const forMatch = attrs.match(/\bfor="([^"]+)"/);
    const hasNestedControl = /<(input|select|textarea)\b/.test(inner);
    assert.ok(forMatch || hasNestedControl, `#479 AC1: label preceding .help must identify its control (${inner.trim()})`);
    if (forMatch) {
      assert.match(html, new RegExp(`id="${forMatch[1]}"`), `#479 AC1: label for="${forMatch[1]}" must match a control id`);
    }
  }

  // Behavioural check on app.js boot: links both for-referenced and wrapped controls,
  // generates unique IDs, and preserves existing aria-describedby tokens.
  const makeHelpControl = (attrs = {}) => {
    const map = new Map(Object.entries(attrs));
    return {
      ...attrs,
      getAttribute(name) { return map.get(name) ?? null; },
      setAttribute(name, val) { map.set(name, String(val)); },
    };
  };
  const forControl = makeHelpControl({ id: "fleet_url" });
  const wrappedControl = makeHelpControl({ name: "host_metrics", "aria-describedby": "existing-hint" });
  const starterManifestControl = makeHelpControl({ id: "fleet-reference-manifest" });
  const manualControl = makeHelpControl({ id: "manual_config_enabled" });
  elementByIdMap = { fleet_url: forControl };
  const helpNodes = [
    { id: "", previousElementSibling: { htmlFor: "fleet_url", control: null } },
    { id: "", previousElementSibling: { htmlFor: "", control: wrappedControl } },
    { id: "", previousElementSibling: { htmlFor: "fleet-reference-manifest", control: starterManifestControl } },
    { id: "", previousElementSibling: { htmlFor: "", control: manualControl } },
  ];
  labelHelpFixtures = helpNodes;
  await bootFreshApp();
  assert.equal(helpNodes[0].id, "fleet_url-help");
  assert.equal(forControl.getAttribute("aria-describedby"), "fleet_url-help");
  assert.equal(helpNodes[1].id, "host_metrics-help");
  assert.equal(wrappedControl.getAttribute("aria-describedby"), "existing-hint host_metrics-help");
  assert.equal(helpNodes[2].id, "fleet-reference-manifest-help");
  assert.equal(starterManifestControl.getAttribute("aria-describedby"), "fleet-reference-manifest-help");
  assert.equal(helpNodes[3].id, "manual_config_enabled-help");
  assert.equal(manualControl.getAttribute("aria-describedby"), "manual_config_enabled-help");
  labelHelpFixtures = [];
  elementByIdMap = {};

  console.log("PASS: #479 help aria-describedby linking, mode-card mark, and aria-current verified");

  const beforePreview = requests.length;
  manualField.value = "logging {}";
  await previewSaved();
  assert.equal(previewPanel.hidden, false);
  assert.equal(previewText.value, 'logging { level = "info" }\n');
  seedManual();
  assert.equal(manualField.value, "logging {}", "seeding must preserve an existing manual configuration");
  manualField.value = " ";
  seedManual();
  assert.equal(manualField.value, " ", "even whitespace is non-empty text");
  manualField.value = "";
  seedManual();
  assert.equal(manualToggle.checked, true);
  assert.equal(manualField.value, previewText.value);
  assert.deepEqual(requests.slice(beforePreview).map(({ method, url }) => [method, url]), [["GET", "api/preview"]], "preview and seed must not save");
  console.log("PASS: preview and manual seeding preserve existing text without saving");
} finally {
  fakeTimers.clear();
  clearBackgroundTimers();
  Date.now = realDateNow;
  globalThis.setTimeout = rawSetTimeout;
  globalThis.clearTimeout = rawClearTimeout;
}
