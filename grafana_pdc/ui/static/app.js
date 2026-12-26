"use strict";

// Ingress serves this page under a path prefix, so every request has to be
// relative. An absolute "/api/status" would escape the prefix and 404.
const STATUS_URL = "api/status";

const IDENTITY_FIELDS = [
  ["hosted_grafana_id", "Hosted Grafana ID"],
  ["cluster", "Cluster"],
  ["domain", "Grafana domain"],
  ["api_fqdn", "API FQDN override"],
  ["gateway_fqdn", "Gateway FQDN override"],
  ["connections", "Connections"],
  ["log_level", "Log level"],
];

function setAgent(responding) {
  const node = document.getElementById("agent");
  node.className = "state " + (responding ? "state-ok" : "state-bad");
  node.textContent = responding
    ? "Agent is responding"
    : "Agent is not responding on its local metrics port";
}

function renderIdentity(options, available) {
  const list = document.getElementById("identity");
  list.replaceChildren();
  if (!available) {
    const term = document.createElement("dt");
    term.textContent = "Configuration unavailable";
    const detail = document.createElement("dd");
    detail.textContent = "The App could not read its options. Check the Configuration tab and App logs.";
    list.append(term, detail);
    return;
  }
  for (const [key, label] of IDENTITY_FIELDS) {
    const value = options[key];
    if (value === undefined || value === null || value === "" || value === 0) continue;
    const term = document.createElement("dt");
    term.textContent = label;
    const detail = document.createElement("dd");
    detail.textContent = String(value);
    list.append(term, detail);
  }
  if (!list.childElementCount) {
    const term = document.createElement("dt");
    term.textContent = "Not configured";
    const detail = document.createElement("dd");
    detail.textContent = "Set the required options on the Configuration tab.";
    list.append(term, detail);
  }
}

function showEndpointMessage(body, message) {
  const row = document.createElement("tr");
  const cell = document.createElement("td");
  cell.colSpan = 3;
  cell.className = "empty";
  cell.textContent = message;
  row.append(cell);
  body.replaceChildren(row);
}

function endpointRow(entry, label = "") {
  const row = document.createElement("tr");
  const destination = document.createElement("td");
  destination.textContent = label ? `${label}: ${entry.endpoint}` : entry.endpoint;
  const result = document.createElement("td");
  result.className = "state " + (entry.reachable ? "state-ok" : "state-bad");
  result.textContent = entry.reachable ? "Reachable" : "Not reachable";
  if (/nothing to test|not tested/.test(entry.detail)) {
    result.className = "state state-unknown";
    result.textContent = "Not tested";
  }
  const detail = document.createElement("td");
  detail.textContent = entry.detail;
  row.append(destination, result, detail);
  return row;
}

function renderEgress(egress) {
  const body = document.getElementById("egress");
  if (!egress) {
    showEndpointMessage(body, "PDC egress was not tested because the cluster configuration is unavailable.");
    return;
  }
  body.replaceChildren(endpointRow(egress.signing_api, "Signing API"), endpointRow(egress.ssh_gateway, "SSH gateway"));
}

function renderEndpoints(endpoints, available) {
  const body = document.getElementById("endpoints");
  if (!available || !endpoints.length) {
    showEndpointMessage(body, available
      ? "No allowlist entries. Every destination reachable from this App is permitted."
      : "Allowlist policy is unknown because the App could not read its configuration.");
    return;
  }
  body.replaceChildren();
  for (const entry of endpoints) {
    body.append(endpointRow(entry));
  }
}

// Every field on this page is derived from one /api/status response. When that
// read fails, leaving the previous render in place would present values from an
// unknown point in the past as current, which is worse than showing nothing.
// The "Last checked" time deliberately survives: it records the last successful
// read and stays true.
function markStale(message) {
  const node = document.getElementById("agent");
  node.className = "state state-unknown";
  node.textContent = message;

  const identity = document.getElementById("identity");
  const term = document.createElement("dt");
  term.textContent = "Unavailable";
  const detail = document.createElement("dd");
  detail.textContent = "The App could not be read, so no value here is current.";
  identity.replaceChildren(term, detail);

  const unknown = "Reachability is unknown while the status read is failing.";
  showEndpointMessage(document.getElementById("egress"), unknown);
  showEndpointMessage(document.getElementById("endpoints"), unknown);
}

let refreshing = false;

async function refresh(announce = true) {
  if (refreshing) return;
  refreshing = true;
  const button = document.getElementById("refresh");
  const liveStatus = document.getElementById("live-status");
  button.setAttribute("aria-disabled", "true");
  if (announce && liveStatus) {
    liveStatus.textContent = "";
  }
  try {
    const response = await fetch(STATUS_URL, { headers: { Accept: "application/json" } });
    if (!response.ok) throw new Error("HTTP " + response.status);
    const status = await response.json();
    setAgent(status.agent_responding);
    renderIdentity(status.options || {}, status.options_available === true);
    renderEgress(status.egress);
    renderEndpoints(status.endpoints || [], status.options_available === true);
    const checkedTime = new Date(status.checked_at).toLocaleTimeString();
    document.getElementById("checked").textContent = checkedTime;
    if (announce && liveStatus) {
      liveStatus.textContent =
        document.getElementById("agent").textContent + ". Last checked " + checkedTime + ".";
    }
  } catch (error) {
    markStale("Could not read status: " + error.message);
    if (liveStatus) {
      liveStatus.textContent = "Could not read status";
    }
  } finally {
    button.removeAttribute("aria-disabled");
    refreshing = false;
  }
}

document.getElementById("refresh").addEventListener("click", () => refresh(true));
refresh(false);
