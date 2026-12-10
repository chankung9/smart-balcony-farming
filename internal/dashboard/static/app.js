"use strict";

const loginPanel = document.querySelector("#login-panel");
const dashboardPanel = document.querySelector("#dashboard-panel");
const loginForm = document.querySelector("#login-form");
const loginMessage = document.querySelector("#login-message");
const dashboardMessage = document.querySelector("#dashboard-message");
const deviceList = document.querySelector("#device-list");
const pollInput = document.querySelector("#poll-seconds");
const refreshButton = document.querySelector("#refresh-button");
const logoutButton = document.querySelector("#logout-button");
const lastRefresh = document.querySelector("#last-refresh");

let csrfToken = "";
let loginCSRFToken = "";
let pollTimer = null;
let refreshInProgress = false;

async function request(path, options = {}) {
  const method = options.method || "GET";
  const headers = { "X-API-Versions": "1" };
  if (options.body !== undefined) {
    headers["Content-Type"] = "application/json";
  }
  if (method !== "GET" && method !== "HEAD" && csrfToken) {
    headers["X-CSRF-Token"] = csrfToken;
  }
  const response = await fetch(path, {
    method,
    headers,
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
    credentials: "same-origin",
    cache: "no-store"
  });
  if (!response.ok) {
    const body = await response.json().catch(() => null);
    const message = body && body.error ? body.error.message : `Request failed (${response.status})`;
    const error = new Error(message);
    error.status = response.status;
    throw error;
  }
  return response.status === 204 ? null : response.json();
}

function showLogin(message = "") {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer);
    pollTimer = null;
  }
  csrfToken = "";
  loginPanel.hidden = false;
  dashboardPanel.hidden = true;
  loginMessage.textContent = message;
}

function showDashboard() {
  loginPanel.hidden = true;
  dashboardPanel.hidden = false;
  loginMessage.textContent = "";
  configurePolling();
}

function configurePolling() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer);
  }
  const requested = Number.parseInt(pollInput.value, 10);
  const seconds = Number.isFinite(requested) ? Math.min(300, Math.max(5, requested)) : 30;
  pollInput.value = String(seconds);
  pollTimer = window.setInterval(() => {
    refreshDashboard().catch(showDashboardError);
  }, seconds * 1000);
}

function element(tag, className, text) {
  const node = document.createElement(tag);
  if (className) {
    node.className = className;
  }
  if (text !== undefined) {
    node.textContent = text;
  }
  return node;
}

function section(title, content) {
  const wrapper = element("section", "data-section");
  wrapper.append(element("h3", "", title));
  wrapper.append(content);
  return wrapper;
}

function dataList(items, emptyText, renderItem) {
  const list = element("ul", "data-list");
  if (!items.length) {
    list.append(element("li", "data-item muted", emptyText));
    return list;
  }
  for (const item of items) {
    const row = element("li", "data-item");
    renderItem(row, item);
    list.append(row);
  }
  return list;
}

function formatTime(value) {
  if (!value) {
    return "Not reported";
  }
  const timestamp = new Date(value);
  return Number.isNaN(timestamp.getTime()) ? "Invalid timestamp" : timestamp.toLocaleString();
}

function observationSource(sourceType) {
  switch (sourceType) {
    case "sensor":
      return "Sensor-reported measurement";
    case "simulation":
      return "Synthetic simulation (not a physical measurement)";
    case "mock":
      return "Mock data";
    case "external_api":
      return "External API data";
    default:
      return "Source type not recognized";
  }
}

function observationItem(row, record) {
  const observation = record.observation || record;
  const value = observation.value === null || observation.value === undefined
    ? "No numeric value"
    : `${observation.value} ${observation.unit}`;
  row.append(element("strong", "", `${observation.metric}: ${value}`));
  row.append(element("p", "muted", observationSource(observation.source_type)));
  row.append(element("p", "muted", `Observed ${formatTime(observation.timestamp)} · quality: ${observation.quality_status}`));
  if (record.ingested_at) {
    row.append(element("p", "muted", `Received ${formatTime(record.ingested_at)}`));
  }
}

function eventItem(row, event) {
  row.append(element("strong", "", event.event_type));
  row.append(element("p", "muted", `Occurred ${formatTime(event.occurred_at)} · received ${formatTime(event.ingested_at)}`));
  const payload = element("pre");
  payload.textContent = JSON.stringify(event.payload || {}, null, 2);
  row.append(payload);
}

function renderDevice(device, data) {
  const card = element("article", "device-card");
  const heading = element("header", "device-heading");
  const identity = element("div");
  identity.append(element("h2", "", device.name));
  identity.append(element("p", "", `${device.id} · administrative status: ${device.status}`));
  identity.append(element("p", "", `Last message received: ${formatTime(device.last_seen_at)}`));
  identity.append(element("p", "", "This is report freshness, not a confirmed live connection."));
  heading.append(identity);
  heading.append(element("span", `freshness ${device.freshness_assessment}`, device.freshness_assessment.replaceAll("_", " ")));
  card.append(heading);

  const content = element("div", "device-content");
  const latest = (data.latest.observations || []).map((item) => item);
  const recent = data.history.observations || [];
  content.append(section("Latest observations", dataList(latest, "No observations received.", observationItem)));
  content.append(section("Observation history", dataList(recent, "No observation history.", observationItem)));
  content.append(section("Actuator, safety, and fault events", dataList(data.events.events || [], "No device events received.", eventItem)));

  const reconciliation = data.reconciliation;
  const states = element("div");
  states.append(element("p", "", `Reconciliation: ${reconciliation.status || "unknown"}`));
  states.append(element("p", "muted", "Reconciliation is derived from desired and last-reported revisions; it is not a live device acknowledgement."));
  if (reconciliation.desired) {
    const desired = reconciliation.desired;
    states.append(element("p", "", `Desired revision ${desired.revision}; policy ${desired.policy.policy_id} v${desired.policy.version}; configuration #${desired.configuration_version}`));
    const policy = element("pre");
    policy.textContent = `Policy\n${JSON.stringify(desired.policy, null, 2)}\n\nConfiguration\n${JSON.stringify(desired.configuration, null, 2)}`;
    states.append(policy);
  } else {
    states.append(element("p", "muted", "No desired policy/configuration has been published."));
  }
  if (reconciliation.reported) {
    states.append(element("p", "", `Last reported revision ${reconciliation.reported.desired_revision} at ${formatTime(reconciliation.reported.reported_at)}; reported status: ${reconciliation.reported.status}.`));
  } else {
    states.append(element("p", "muted", "No reported state has been received."));
  }
  states.append(element("p", "muted", "Reported state is the device’s last report, not a live acknowledgement."));
  content.append(section("Desired, reported, and policy/configuration state", states));
  card.append(content);
  return card;
}

async function loadDevice(device) {
  const base = `/management/devices/${encodeURIComponent(device.id)}`;
  const [latest, history, events, reconciliation] = await Promise.all([
    request(`${base}/observations/latest`),
    request(`${base}/observations?limit=20`),
    request(`${base}/events?limit=20`),
    request(`${base}/reconciliation`)
  ]);
  return renderDevice(device, { latest, history, events, reconciliation });
}

async function refreshDashboard() {
  if (refreshInProgress) {
    return;
  }
  refreshInProgress = true;
  refreshButton.disabled = true;
  dashboardMessage.textContent = "Refreshing from backend APIs…";
  try {
    const result = await request("/management/devices?limit=100");
    const cards = await Promise.all(result.devices.map(loadDevice));
    deviceList.replaceChildren(...cards);
    lastRefresh.textContent = `Backend data fetched at ${new Date().toLocaleString()}`;
    dashboardMessage.textContent = result.devices.length ? "" : "No registered devices.";
  } finally {
    refreshButton.disabled = false;
    refreshInProgress = false;
  }
}

function showDashboardError(error) {
  if (error.status === 401) {
    showLogin("Your administrator session expired. Please sign in again.");
    return;
  }
  dashboardMessage.textContent = error.message || "Dashboard data could not be loaded.";
}

loginForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  loginMessage.textContent = "";
  try {
    if (!loginCSRFToken) {
      const csrf = await request("/management/csrf");
      loginCSRFToken = csrf.csrf_token;
    }
    const response = await fetch("/management/session", {
      method: "POST",
      headers: {
        "X-API-Versions": "1",
        "Content-Type": "application/json",
        "X-CSRF-Token": loginCSRFToken
      },
      credentials: "same-origin",
      cache: "no-store",
      body: JSON.stringify({
        username: document.querySelector("#username").value,
        password: document.querySelector("#password").value
      })
    });
    const body = await response.json();
    if (!response.ok) {
      if (response.status === 403) {
        loginCSRFToken = "";
      }
      throw new Error(body && body.error ? body.error.message : "Sign in failed.");
    }
    csrfToken = body.csrf_token;
    loginCSRFToken = "";
    document.querySelector("#password").value = "";
    showDashboard();
    await refreshDashboard().catch(showDashboardError);
  } catch (error) {
    loginMessage.textContent = error.message || "Sign in failed.";
  }
});

refreshButton.addEventListener("click", () => {
  refreshDashboard().catch(showDashboardError);
});

pollInput.addEventListener("change", configurePolling);

logoutButton.addEventListener("click", async () => {
  try {
    await request("/management/session", { method: "DELETE" });
    showLogin("You have signed out.");
  } catch (error) {
    showDashboardError(error);
  }
});

async function initialize() {
  let session;
  try {
    session = await request("/management/session");
  } catch (error) {
    if (error.status !== 401) {
      loginMessage.textContent = error.message;
    }
    try {
      const csrf = await request("/management/csrf");
      loginCSRFToken = csrf.csrf_token;
    } catch (csrfError) {
      loginMessage.textContent = csrfError.message;
    }
    showLogin(loginMessage.textContent);
    return;
  }
  csrfToken = session.csrf_token;
  showDashboard();
  await refreshDashboard().catch(showDashboardError);
}

initialize();
