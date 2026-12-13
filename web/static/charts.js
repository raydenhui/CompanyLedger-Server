(() => {
  const SVG_NS = "http://www.w3.org/2000/svg";

  function tr(key, fallback) {
    return window.CompanyLedgerI18n?.t(key) || fallback;
  }

  function trCategory(raw) {
    return window.CompanyLedgerI18n?.tCategory(raw) || raw;
  }

  function el(tag, attrs = {}, text = null) {
    const node = document.createElementNS(SVG_NS, tag);
    for (const [k, v] of Object.entries(attrs)) {
      node.setAttribute(k, String(v));
    }
    if (text !== null) node.textContent = text;
    return node;
  }

  function compactGil(v) {
    const abs = Math.abs(v);
    if (abs >= 1_000_000_000) return `${(v / 1_000_000_000).toFixed(1)}B`;
    if (abs >= 1_000_000) return `${(v / 1_000_000).toFixed(1)}M`;
    if (abs >= 1_000) return `${(v / 1_000).toFixed(0)}k`;
    return String(v);
  }

  function truncateLabel(raw, maxLen) {
    if (!raw || raw.length <= maxLen) return raw || "";
    return `${raw.slice(0, maxLen - 1)}…`;
  }

  function renderBalanceChart(container, points) {
    container.replaceChildren();
    if (!points || points.length === 0) {
      const p = document.createElement("p");
      p.className = "muted text-sm";
      p.textContent = tr("dash.chart.balanceEmpty", "Record transactions to view chest balance history.");
      container.append(p);
      return;
    }

    const w = 540;
    const h = 196;
    const padL = 56;
    const padR = 16;
    const padT = 22;
    const padB = 26;
    const innerW = w - padL - padR;
    const innerH = h - padT - padB;

    const vals = points.map((p) => p.chest_balance_gil);
    const minV = Math.min(0, ...vals);
    let maxV = Math.max(...vals);
    if (maxV === minV) maxV = minV + 1;

    const xOf = (i) =>
      points.length === 1 ? padL + innerW / 2 : padL + (i / (points.length - 1)) * innerW;
    const yOf = (v) => padT + innerH - ((v - minV) / (maxV - minV)) * innerH;

    const svg = el("svg", {
      viewBox: `0 0 ${w} ${h}`,
      role: "img",
      "aria-label": tr("dash.chart.balanceAria", "Chest balance trend over time"),
    });

    for (let tick = 0; tick <= 3; tick++) {
      const val = minV + ((maxV - minV) * tick) / 3;
      const y = yOf(val);
      svg.append(
        el("line", { x1: padL, y1: y, x2: w - padR, y2: y, stroke: "var(--border)", "stroke-width": "1" }),
        el("text", { x: padL - 8, y: y + 3.5, "text-anchor": "end", fill: "var(--ink-muted)", "font-size": "10", "font-family": "var(--font-mono)" }, compactGil(Math.round(val)))
      );
    }

    const linePts = points.map((p, i) => `${xOf(i).toFixed(1)},${yOf(p.chest_balance_gil).toFixed(1)}`).join(" ");
    const areaPts = `${xOf(0).toFixed(1)},${yOf(minV).toFixed(1)} ${linePts} ${xOf(points.length - 1).toFixed(1)},${yOf(minV).toFixed(1)}`;

    const readout = el("text", {
      x: w - padR,
      y: 12,
      "text-anchor": "end",
      fill: "var(--ink-muted)",
      "font-size": "10.5",
      "font-family": "var(--font-mono)",
    }, `${points[points.length - 1].date}: ${compactGil(points[points.length - 1].chest_balance_gil)} Gil`);

    svg.append(
      el("polygon", { points: areaPts, fill: "var(--accent)", "fill-opacity": "0.1" }),
      el("polyline", { points: linePts, fill: "none", stroke: "var(--accent)", "stroke-width": "2.2", "stroke-linejoin": "round", "stroke-linecap": "round" }),
      readout
    );

    const activeDot = el("circle", {
      cx: xOf(points.length - 1),
      cy: yOf(points[points.length - 1].chest_balance_gil),
      r: 4,
      fill: "var(--accent)",
    });
    svg.append(activeDot);

    // Interactive accessible focus/hover hit targets on points
    const step = Math.max(1, Math.floor(points.length / 24));
    points.forEach((p, idx) => {
      if (idx !== 0 && idx !== points.length - 1 && idx % step !== 0) return;
      const hit = el("circle", {
        cx: xOf(idx),
        cy: yOf(p.chest_balance_gil),
        r: 7,
        fill: "transparent",
        class: "chart-point",
        tabindex: "0",
        "aria-label": `${p.date}: ${p.chest_balance_gil.toLocaleString()} Gil`,
      });
      const activate = () => {
        activeDot.setAttribute("cx", String(xOf(idx)));
        activeDot.setAttribute("cy", String(yOf(p.chest_balance_gil)));
        readout.textContent = `${p.date}: ${compactGil(p.chest_balance_gil)} Gil`;
      };
      hit.addEventListener("mouseenter", activate);
      hit.addEventListener("focus", activate);
      svg.append(hit);
    });

    svg.append(
      el("text", { x: padL, y: h - 6, fill: "var(--ink-muted)", "font-size": "10", "font-family": "var(--font-mono)" }, points[0].date),
      el("text", { x: w - padR, y: h - 6, "text-anchor": "end", fill: "var(--ink-muted)", "font-size": "10", "font-family": "var(--font-mono)" }, points[points.length - 1].date)
    );

    container.append(svg);
  }

  function renderExpenseChart(container, items) {
    container.replaceChildren();
    if (!items || items.length === 0) {
      const p = document.createElement("p");
      p.className = "muted text-sm";
      p.textContent = tr("dash.chart.expenseEmpty", "No operating expenses recorded yet.");
      container.append(p);
      return;
    }

    const top = items.slice(0, 6);
    const maxAmt = Math.max(1, ...top.map((x) => x.amount_gil));
    const rowH = 30;
    const h = top.length * rowH + 8;
    const w = 540;
    const labelW = 178;
    const barMaxW = 240;

    const svg = el("svg", {
      viewBox: `0 0 ${w} ${h}`,
      role: "img",
      "aria-label": tr("dash.chart.expenseAria", "Operating expense breakdown by category"),
    });

    top.forEach((item, idx) => {
      const y = idx * rowH + 6;
      const bw = Math.max(4, (item.amount_gil / maxAmt) * barMaxW);
      const label = truncateLabel(trCategory(item.category), 22);
      svg.append(
        el("text", { x: 0, y: y + 14, fill: "var(--ink)", "font-size": "11.5" }, label),
        el("rect", { x: labelW, y: y + 4, width: barMaxW, height: 12, rx: 3, fill: "var(--surface-subtle)", stroke: "var(--border)", "stroke-width": "0.75" }),
        el("rect", { x: labelW, y: y + 4, width: bw.toFixed(1), height: 12, rx: 3, fill: "var(--accent)" }),
        el("text", { x: labelW + barMaxW + 10, y: y + 14, fill: "var(--ink-muted)", "font-size": "11", "font-family": "var(--font-mono)" }, `${compactGil(item.amount_gil)} (${item.percent.toFixed(1)}%)`)
      );
    });

    container.append(svg);
  }

  window.CompanyLedgerCharts = {
    renderBalanceChart,
    renderExpenseChart,
  };
})();
