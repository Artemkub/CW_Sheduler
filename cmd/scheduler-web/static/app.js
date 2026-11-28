function cssVar(name) {
  return getComputedStyle(document.body).getPropertyValue(name).trim();
}
if (new URLSearchParams(window.location.search).get("theme") === "light") {
  document.body.classList.add("light");
}

"use strict";

const form = document.getElementById("run-form");
const runBtn = document.getElementById("run-btn");
const formError = document.getElementById("form-error");
const liveStatus = document.getElementById("live-status");
const summaryEl = document.getElementById("summary");
const sysinfoEl = document.getElementById("sysinfo");
const canvas = document.getElementById("chart");
const ctx = canvas.getContext("2d");
const statesBarsEl = document.getElementById("states-bars");
const ganttCanvas = document.getElementById("gantt");
const ganttCtx = ganttCanvas.getContext("2d");
const ganttStatusEl = document.getElementById("gantt-status");

const workloadSelect = document.getElementById("workload");
const modeSelect = document.getElementById("mode");

function updateFieldVisibility() {
  const kind = workloadSelect.value;
  const mode = modeSelect.value;
  const show = (selector, on) => {
    document.querySelectorAll(selector).forEach((el) => {
      el.dataset.hidden = on ? "false" : "true";
    });
  };
  show(".grp-cpu", kind === "cpu" || kind === "mixed" || kind === "uneven");
  show(".grp-io", kind === "io" || kind === "mixed");
  show(".grp-mixed", kind === "mixed");
  show(".grp-uneven", kind === "uneven");
  show(".grp-sustained", mode === "sustained");
}
workloadSelect.addEventListener("change", updateFieldVisibility);
modeSelect.addEventListener("change", updateFieldVisibility);
updateFieldVisibility();

fetch("/api/system")
  .then((r) => r.json())
  .then((s) => {
    sysinfoEl.textContent =
      `Go ${s.goVersion} · логических CPU: ${s.numCPU} · текущий GOMAXPROCS: ${s.gomaxprocs}`;
  })
  .catch(() => {
    sysinfoEl.textContent = "не удалось получить сведения о системе";
  });

const chart = { points: [], maxT: 1, maxY: 1 };

function resetChart() {
  chart.points = [];
  chart.maxT = 1;
  chart.maxY = 1;
  drawChart();
}

function pushPoint(tMs, y) {
  chart.points.push({ t: tMs, y });
  if (tMs > chart.maxT) chart.maxT = tMs;
  if (y > chart.maxY) chart.maxY = y;
  drawChart();
}

function drawChart() {
  const w = canvas.width;
  const h = canvas.height;
  ctx.clearRect(0, 0, w, h);

  const padL = 56, padR = 16, padT = 16, padB = 34;
  const plotW = w - padL - padR;
  const plotH = h - padT - padB;

  ctx.strokeStyle = cssVar("--border");
  ctx.fillStyle = cssVar("--muted");
  ctx.font = "12px Segoe UI, Arial, sans-serif";
  ctx.lineWidth = 1;

  const yTicks = 5;
  for (let i = 0; i <= yTicks; i++) {
    const y = padT + (plotH * i) / yTicks;
    ctx.beginPath();
    ctx.moveTo(padL, y);
    ctx.lineTo(w - padR, y);
    ctx.stroke();
    const val = Math.round(chart.maxY * (1 - i / yTicks));
    ctx.fillText(String(val), 6, y + 4);
  }

  const xTicks = 5;
  for (let i = 0; i <= xTicks; i++) {
    const x = padL + (plotW * i) / xTicks;
    const val = Math.round((chart.maxT * i) / xTicks);
    ctx.fillText(val + " мс", x - 14, h - 10);
  }

  ctx.strokeStyle = cssVar("--accent");
  ctx.fillStyle = cssVar("--muted");
  ctx.lineWidth = 2;

  if (chart.points.length > 0) {
    ctx.beginPath();
    chart.points.forEach((p, i) => {
      const x = padL + (p.t / chart.maxT) * plotW;
      const y = padT + plotH - (p.y / chart.maxY) * plotH;
      if (i === 0) ctx.moveTo(x, y);
      else ctx.lineTo(x, y);
    });
    ctx.stroke();
  }

  ctx.strokeStyle = cssVar("--border");
  ctx.beginPath();
  ctx.moveTo(padL, padT);
  ctx.lineTo(padL, h - padB);
  ctx.lineTo(w - padR, h - padB);
  ctx.stroke();
}

resetChart();

function resetStates() {
  statesBarsEl.innerHTML = "";
}

function renderStates(counts) {
  const entries = Object.entries(counts).sort((a, b) => b[1] - a[1]);
  if (!entries.length) return;
  const max = entries.length ? entries[0][1] : 1;
  statesBarsEl.innerHTML = "";
  for (const [label, count] of entries) {
    const row = document.createElement("div");
    row.className = "state-row";

    const labelEl = document.createElement("div");
    labelEl.className = "state-label";
    labelEl.textContent = label;
    labelEl.title = label;

    const track = document.createElement("div");
    track.className = "state-bar-track";
    const fill = document.createElement("div");
    fill.className = "state-bar-fill";
    fill.style.width = Math.max(2, (count / max) * 100) + "%";
    track.appendChild(fill);

    const countEl = document.createElement("div");
    countEl.className = "state-count";
    countEl.textContent = String(count);

    row.appendChild(labelEl);
    row.appendChild(track);
    row.appendChild(countEl);
    statesBarsEl.appendChild(row);
  }
}

function resetGantt() {
  ganttCtx.clearRect(0, 0, ganttCanvas.width, ganttCanvas.height);
  ganttStatusEl.textContent = "";
}

function colorForGoroutine(g) {
  const hue = (g * 47) % 360;
  return `hsl(${hue}, 65%, 55%)`;
}

function renderGantt(data) {
  const w = ganttCanvas.width;
  const h = ganttCanvas.height;
  ganttCtx.clearRect(0, 0, w, h);

  const procs = Math.max(1, data.procs);
  const totalMs = Math.max(1, data.totalMs);
  const padL = 46, padR = 12, padT = 10, padB = 26;
  const plotW = w - padL - padR;
  const plotH = h - padT - padB;
  const rowH = plotH / procs;

  ganttCtx.font = "11px Segoe UI, Arial, sans-serif";
  ganttCtx.fillStyle = cssVar("--muted");
  ganttCtx.strokeStyle = cssVar("--border");

  for (let p = 0; p < procs; p++) {
    const y = padT + p * rowH;
    ganttCtx.beginPath();
    ganttCtx.moveTo(padL, y);
    ganttCtx.lineTo(w - padR, y);
    ganttCtx.stroke();
    ganttCtx.fillText("P" + p, 6, y + rowH / 2 + 4);
  }
  ganttCtx.beginPath();
  ganttCtx.moveTo(padL, padT + plotH);
  ganttCtx.lineTo(w - padR, padT + plotH);
  ganttCtx.stroke();

  for (const seg of data.segments || []) {
    const x0 = padL + (seg.startMs / totalMs) * plotW;
    const x1 = padL + (seg.endMs / totalMs) * plotW;
    const y = padT + seg.p * rowH + 2;
    ganttCtx.fillStyle = colorForGoroutine(seg.g);
    ganttCtx.fillRect(x0, y, Math.max(1, x1 - x0), rowH - 4);
  }

  const xTicks = 5;
  ganttCtx.fillStyle = cssVar("--muted");
  for (let i = 0; i <= xTicks; i++) {
    const x = padL + (plotW * i) / xTicks;
    const val = Math.round((totalMs * i) / xTicks);
    ganttCtx.fillText(val + " мс", x - 12, h - 8);
  }

  ganttStatusEl.textContent =
    `${(data.segments || []).length} интервалов выполнения на ${procs} процессорах (P)` +
    (data.truncated ? " — список обрезан, показаны первые интервалы." : ".") +
    " Один цвет = одна горутина; если её цвет появляется на разных строках — это перенос между P (work stealing) или обычная передача горутины другому P планировщиком.";
}

resetGantt();

let currentSource = null;

function buildQuery() {
  const fd = new FormData(form);
  const mode = fd.get("mode");
  const durationMs = mode === "sustained" ? fd.get("durationMs") : "0";
  const params = new URLSearchParams({
    workers: fd.get("workers"),
    workload: fd.get("workload"),
    workSizeM: fd.get("workSizeM"),
    sleepMs: fd.get("sleepMs"),
    mixedRatio: fd.get("mixedRatio"),
    unevenHeavyFrac: fd.get("unevenHeavyFrac"),
    unevenHeavyMult: fd.get("unevenHeavyMult"),
    gomaxprocs: fd.get("gomaxprocs"),
    durationMs,
    sampleMs: "50",
  });
  return params.toString();
}

form.addEventListener("submit", (e) => {
  e.preventDefault();
  formError.textContent = "";
  summaryEl.textContent = "";
  resetChart();
  resetStates();
  resetGantt();
  ganttStatusEl.textContent = "Ожидание завершения запуска…";

  if (currentSource) {
    currentSource.close();
    currentSource = null;
  }

  runBtn.disabled = true;
  runBtn.textContent = "Выполняется…";
  liveStatus.textContent = "Запуск…";

  const qs = buildQuery();
  const source = new EventSource("/api/run?" + qs);
  currentSource = source;

  source.addEventListener("start", (ev) => {
    const d = JSON.parse(ev.data);
    liveStatus.textContent =
      `Идёт запуск: ${d.workload}, ${d.workers} задач, GOMAXPROCS=${d.gomaxprocs}, CPU=${d.numCPU}`;
  });

  source.addEventListener("sample", (ev) => {
    const d = JSON.parse(ev.data);
    pushPoint(d.tMs, d.goroutines);
    liveStatus.textContent = `t = ${d.tMs} мс, живых горутин: ${d.goroutines}`;
  });

  source.addEventListener("states", (ev) => {
    renderStates(JSON.parse(ev.data));
  });

  source.addEventListener("done", (ev) => {
    const d = JSON.parse(ev.data);
    liveStatus.textContent = "Готово.";
    summaryEl.textContent =
      `Время выполнения: ${d.durationMs} мс\n` +
      `Завершено задач: ${d.completed}\n` +
      `Пропускная способность: ${d.throughputPerS.toFixed(2)} задач/с\n` +
      `GOMAXPROCS: ${d.gomaxprocs}, логических CPU: ${d.numCPU}`;
    ganttStatusEl.textContent = "Строим диаграмму по трассировке…";
  });

  source.addEventListener("gantt", (ev) => {
    renderGantt(JSON.parse(ev.data));
    finishRun();
  });

  source.addEventListener("ganttSkipped", (ev) => {
    const d = JSON.parse(ev.data);
    ganttStatusEl.textContent = "Диаграмма не построена: " + d.reason;
    finishRun();
  });

  source.onerror = () => {
    if (source.readyState === EventSource.CLOSED) {
      formError.textContent =
        "Не удалось выполнить запуск (сервер занят другим запуском или недопустимые параметры).";
    }
    finishRun();
  };

  function finishRun() {
    source.close();
    currentSource = null;
    runBtn.disabled = false;
    runBtn.textContent = "Запустить";
  }
});

(function prefillFromURL() {
  const q = new URLSearchParams(window.location.search);
  let any = false;
  for (const [key, value] of q.entries()) {
    const el = form.elements.namedItem(key);
    if (el && "value" in el) {
      el.value = value;
      any = true;
    }
  }
  if (any) updateFieldVisibility();
  if (q.get("autorun") === "1") form.requestSubmit();
})();
