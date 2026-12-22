"use strict";

// Dashboard client: polls the local REST API and renders metric
// cards, a history chart (plain canvas, no chart library), the
// endpoint health table and recent alerts.

const REFRESH_MS = 10000;

function el(id) {
  return document.getElementById(id);
}

function formatPercent(value) {
  if (value === null || value === undefined || Number.isNaN(value)) return "–";
  return value.toFixed(1) + "%";
}

function formatBytes(bytes) {
  if (!bytes) return "0 B";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let size = bytes;
  let unit = 0;
  while (size >= 1024 && unit < units.length - 1) {
    size /= 1024;
    unit += 1;
  }
  return size.toFixed(unit === 0 ? 0 : 1) + " " + units[unit];
}

function formatUptime(seconds) {
  if (!seconds) return "–";
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  if (days > 0) return days + "d " + hours + "h";
  if (hours > 0) return hours + "h " + minutes + "m";
  return minutes + "m";
}

function setBar(id, percent) {
  const bar = el(id);
  const clamped = Math.max(0, Math.min(100, percent || 0));
  bar.style.width = clamped + "%";
  bar.className = clamped >= 90 ? "bad" : clamped >= 75 ? "warn" : "";
}

function renderMetrics(snapshot) {
  el("host-line").textContent =
    snapshot.hostname + " · " + snapshot.os + "/" + snapshot.arch +
    " · " + snapshot.go_version + " · updated " +
    new Date(snapshot.timestamp).toLocaleTimeString("en-AU");

  el("cpu-percent").textContent = formatPercent(snapshot.cpu.percent);
  setBar("cpu-bar", snapshot.cpu.percent);
  el("cpu-detail").textContent =
    snapshot.cpu.cores + " cores · load " +
    snapshot.cpu.load1.toFixed(2) + " / " +
    snapshot.cpu.load5.toFixed(2) + " / " +
    snapshot.cpu.load15.toFixed(2);

  el("memory-percent").textContent = formatPercent(snapshot.memory.percent);
  setBar("memory-bar", snapshot.memory.percent);
  el("memory-detail").textContent =
    formatBytes(snapshot.memory.used_bytes) + " used of " +
    formatBytes(snapshot.memory.total_bytes);

  el("disk-percent").textContent = formatPercent(snapshot.disk.percent);
  setBar("disk-bar", snapshot.disk.percent);
  el("disk-detail").textContent =
    snapshot.disk.path + " · " + formatBytes(snapshot.disk.free_bytes) +
    " free of " + formatBytes(snapshot.disk.total_bytes);

  el("uptime").textContent = formatUptime(snapshot.uptime_seconds);
  el("uptime-detail").textContent =
    snapshot.processes + " processes · " + snapshot.goroutines + " goroutines";
}

function renderEndpoints(results) {
  const tbody = el("endpoint-rows");
  tbody.textContent = "";
  if (!results || results.length === 0) {
    const row = tbody.insertRow();
    const cell = row.insertCell();
    cell.colSpan = 6;
    cell.textContent = "No endpoints configured.";
    return;
  }
  let allHealthy = true;
  results.forEach(function (result) {
    if (!result.healthy) allHealthy = false;
    const row = tbody.insertRow();
    row.insertCell().textContent = result.name;
    row.insertCell().textContent = result.url;
    const status = row.insertCell();
    status.textContent = result.healthy ? "Healthy" : "Unhealthy";
    status.className = result.healthy ? "healthy" : "unhealthy";
    row.insertCell().textContent = result.status_code || "—";
    row.insertCell().textContent = result.latency_ms.toFixed(1) + " ms";
    row.insertCell().textContent =
      new Date(result.checked_at).toLocaleTimeString("en-AU");
  });
  const pill = el("overall-status");
  pill.textContent = allHealthy ? "All endpoints healthy" : "Endpoint problem";
  pill.className = "status-pill " + (allHealthy ? "ok" : "bad");
}

function renderAlerts(alerts) {
  const list = el("alert-list");
  list.textContent = "";
  if (!alerts || alerts.length === 0) {
    const item = document.createElement("li");
    item.className = "none";
    item.textContent = "No alerts fired recently.";
    list.appendChild(item);
    return;
  }
  alerts.slice().reverse().forEach(function (alert) {
    const item = document.createElement("li");
    item.className = alert.severity === "critical" ? "critical" : "";
    item.textContent =
      new Date(alert.fired_at).toLocaleString("en-AU") + " — " + alert.message;
    list.appendChild(item);
  });
}

function drawHistory(records) {
  const canvas = el("history-chart");
  const ctx = canvas.getContext("2d");
  const width = canvas.width;
  const height = canvas.height;
  ctx.clearRect(0, 0, width, height);

  // Grid lines at 0/25/50/75/100%.
  ctx.strokeStyle = "#334155";
  ctx.fillStyle = "#94a3b8";
  ctx.font = "11px sans-serif";
  [0, 25, 50, 75, 100].forEach(function (pct) {
    const y = height - (pct / 100) * (height - 20) - 10;
    ctx.beginPath();
    ctx.moveTo(36, y);
    ctx.lineTo(width - 8, y);
    ctx.stroke();
    ctx.fillText(pct + "%", 2, y + 4);
  });

  if (!records || records.length < 2) {
    el("history-note").textContent =
      "History chart appears after at least two collection cycles.";
    return;
  }
  el("history-note").textContent =
    records.length + " samples · oldest " +
    new Date(records[0].timestamp).toLocaleTimeString("en-AU") +
    " · newest " +
    new Date(records[records.length - 1].timestamp).toLocaleTimeString("en-AU");

  const series = [
    { key: "cpu", colour: "#38bdf8" },
    { key: "memory", colour: "#a78bfa" },
    { key: "disk", colour: "#34d399" },
  ];
  series.forEach(function (entry) {
    ctx.strokeStyle = entry.colour;
    ctx.lineWidth = 2;
    ctx.beginPath();
    records.forEach(function (record, index) {
      const value = record.snapshot[entry.key].percent || 0;
      const x = 36 + (index / (records.length - 1)) * (width - 44);
      const y = height - (Math.min(100, value) / 100) * (height - 20) - 10;
      if (index === 0) ctx.moveTo(x, y);
      else ctx.lineTo(x, y);
    });
    ctx.stroke();
  });
  ctx.lineWidth = 1;
}

async function fetchJSON(path, options) {
  const response = await fetch(path, options);
  if (!response.ok) {
    throw new Error(path + " returned " + response.status);
  }
  return response.json();
}

async function refresh() {
  try {
    const [snapshot, endpoints, alerts, history] = await Promise.all([
      fetchJSON("/api/metrics"),
      fetchJSON("/api/endpoints"),
      fetchJSON("/api/alerts"),
      fetchJSON("/api/history?limit=120"),
    ]);
    renderMetrics(snapshot);
    renderEndpoints(endpoints.results);
    renderAlerts(alerts.alerts);
    drawHistory(history.records);
  } catch (error) {
    const pill = el("overall-status");
    pill.textContent = "API unreachable";
    pill.className = "status-pill bad";
    el("host-line").textContent = "Could not load data: " + error.message;
  }
}

el("collect-btn").addEventListener("click", async function () {
  const button = el("collect-btn");
  button.disabled = true;
  try {
    await fetchJSON("/api/collect", { method: "POST" });
    await refresh();
  } catch (error) {
    el("host-line").textContent = "Collect failed: " + error.message;
  } finally {
    button.disabled = false;
  }
});

refresh();
setInterval(refresh, REFRESH_MS);
