// 桥梁应变监测数据质量核查前端逻辑。
// 覆盖一条核心业务操作（数据回传）与两项派生查询（风险应变计、漂移统计）。

const $ = (id) => document.getElementById(id);

function show(el) { el.classList.remove("hidden"); }
function hide(el) { el.classList.add("hidden"); }

function showGlobalError(msg) {
  const box = $("global-error");
  box.textContent = msg;
  show(box);
}
function clearGlobalError() { hide($("global-error")); }

async function api(path, options = {}) {
  const resp = await fetch(path, {
    headers: { "Content-Type": "application/json" },
    ...options,
  });
  let body = null;
  try { body = await resp.json(); } catch (_) { body = null; }
  if (!resp.ok) {
    const msg = body && body.error ? body.error.message : `请求失败 (${resp.status})`;
    throw new Error(msg);
  }
  return body;
}

function setLoading(loadingEl, tableEl, emptyEl, on) {
  if (on) {
    show(loadingEl); hide(tableEl); hide(emptyEl);
  } else {
    hide(loadingEl);
  }
}

function renderRows(tbody, rows, tableEl, emptyEl) {
  tbody.innerHTML = "";
  if (rows.length === 0) {
    hide(tableEl); show(emptyEl);
    return;
  }
  hide(emptyEl); show(tableEl);
  for (const row of rows) tbody.appendChild(row);
}

function td(text, className) {
  const cell = document.createElement("td");
  cell.textContent = text;
  if (className) cell.className = className;
  return cell;
}

function rateClass(rate) {
  if (rate >= 0.1) return "rate-high";
  if (rate > 0) return "rate-mid";
  return "";
}

async function loadHealth() {
  const badge = $("health-badge");
  try {
    await api("/healthz");
    badge.textContent = "服务正常";
    badge.className = "badge badge-ok";
  } catch (e) {
    badge.textContent = "服务不可用";
    badge.className = "badge badge-error";
  }
}

async function loadRiskGauges() {
  const loading = $("risk-loading"), table = $("risk-table"), empty = $("risk-empty");
  setLoading(loading, table, empty, true);
  try {
    const data = await api("/api/v1/queries/risk-gauges?days=7");
    const items = data.items || [];
    $("kpi-risk").textContent = items.length;
    const rows = items.map((it) => {
      const tr = document.createElement("tr");
      tr.appendChild(td(it.gauge_code));
      tr.appendChild(td(it.section_name));
      tr.appendChild(td(it.segment_name));
      tr.appendChild(td((it.missing_rate * 100).toFixed(2) + "%", rateClass(it.missing_rate)));
      tr.appendChild(td(it.status));
      return tr;
    });
    renderRows($("risk-tbody"), rows, table, empty);
  } catch (e) {
    showGlobalError("风险应变计查询失败：" + e.message);
    hide(table); show(empty);
  } finally {
    hide(loading);
  }
}

async function loadDriftSegments() {
  const loading = $("drift-loading"), table = $("drift-table"), empty = $("drift-empty");
  setLoading(loading, table, empty, true);
  try {
    const data = await api("/api/v1/queries/drift-segments");
    const items = data.items || [];
    $("kpi-drift").textContent = items.reduce((sum, it) => sum + it.exceed_count, 0);
    const rows = items.map((it) => {
      const tr = document.createElement("tr");
      tr.appendChild(td(it.code));
      tr.appendChild(td(String(it.threshold_ms)));
      tr.appendChild(td(String(it.last_drift_ms)));
      tr.appendChild(td(String(it.exceed_count), it.exceed_count > 0 ? "rate-high" : ""));
      return tr;
    });
    renderRows($("drift-tbody"), rows, table, empty);
  } catch (e) {
    showGlobalError("漂移统计查询失败：" + e.message);
    hide(table); show(empty);
  } finally {
    hide(loading);
  }
}

async function loadMissing() {
  const loading = $("missing-loading"), table = $("missing-table"), empty = $("missing-empty");
  setLoading(loading, table, empty, true);
  try {
    const data = await api("/api/v1/missing-intervals?page_size=20&sort=created_at&order=desc");
    const items = data.items || [];
    const rows = items.map((it) => {
      const tr = document.createElement("tr");
      tr.appendChild(td(it.gauge_id));
      tr.appendChild(td(it.window_id));
      tr.appendChild(td((it.missing_rate * 100).toFixed(2) + "%", rateClass(it.missing_rate)));
      tr.appendChild(td(it.status));
      tr.appendChild(td((it.updated_at || "").replace("T", " ").slice(0, 19)));
      return tr;
    });
    renderRows($("missing-tbody"), rows, table, empty);
  } catch (e) {
    showGlobalError("缺测区间查询失败：" + e.message);
    hide(table); show(empty);
  } finally {
    hide(loading);
  }
}

async function loadAnomalyKpi() {
  try {
    const data = await api("/api/v1/anomalies?page_size=1&status=OPEN");
    let total = data.total || 0;
    const ack = await api("/api/v1/anomalies?page_size=1&status=ACKNOWLEDGED");
    total += ack.total || 0;
    $("kpi-anomaly").textContent = total;
  } catch (e) {
    $("kpi-anomaly").textContent = "—";
  }
}

async function loadWindowOptions() {
  const select = $("ingest-window");
  select.innerHTML = "";
  try {
    const data = await api("/api/v1/windows?page_size=50&sort=created_at&order=desc");
    const items = (data.items || []).filter((w) => w.status === "OPEN" || w.status === "INCOMPLETE");
    if (items.length === 0) {
      const opt = document.createElement("option");
      opt.value = "";
      opt.textContent = "暂无待回传窗口";
      select.appendChild(opt);
      $("ingest-submit").disabled = true;
      return;
    }
    $("ingest-submit").disabled = false;
    for (const w of items) {
      const opt = document.createElement("option");
      opt.value = w.id;
      opt.textContent = `${w.id}（应收 ${w.expected_count}）`;
      select.appendChild(opt);
    }
  } catch (e) {
    const opt = document.createElement("option");
    opt.value = "";
    opt.textContent = "窗口加载失败";
    select.appendChild(opt);
    $("ingest-submit").disabled = true;
    showGlobalError("窗口列表加载失败：" + e.message);
  }
}

async function submitIngest(event) {
  event.preventDefault();
  clearGlobalError();
  const btn = $("ingest-submit");
  const result = $("ingest-result");
  const windowId = $("ingest-window").value;
  const received = Number($("ingest-received").value);
  const drift = Number($("ingest-drift").value);
  if (!windowId) {
    result.className = "alert alert-warn";
    result.textContent = "请选择采样窗口";
    show(result);
    return;
  }
  btn.disabled = true;
  btn.textContent = "提交中…";
  try {
    const data = await api(`/api/v1/windows/${windowId}/ingest`, {
      method: "POST",
      body: JSON.stringify({ received_count: received, drift_ms: drift }),
    });
    result.className = "alert alert-ok";
    result.textContent = `回传成功：缺失率 ${(data.missing_rate * 100).toFixed(2)}%，窗口状态 ${data.status}`;
    show(result);
    await Promise.all([loadRiskGauges(), loadMissing(), loadWindowOptions(), loadAnomalyKpi()]);
  } catch (e) {
    result.className = "alert alert-error";
    result.textContent = "回传失败：" + e.message;
    show(result);
  } finally {
    btn.disabled = false;
    btn.textContent = "提交回传";
  }
}

function init() {
  $("ingest-form").addEventListener("submit", submitIngest);
  $("risk-refresh").addEventListener("click", loadRiskGauges);
  $("drift-refresh").addEventListener("click", loadDriftSegments);
  $("missing-refresh").addEventListener("click", loadMissing);
  loadHealth();
  loadRiskGauges();
  loadDriftSegments();
  loadMissing();
  loadAnomalyKpi();
  loadWindowOptions();
}

document.addEventListener("DOMContentLoaded", init);
