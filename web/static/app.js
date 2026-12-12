(() => {
  const i18n = window.CompanyLedgerI18n;
  const {
    t,
    fmtGil,
    fmtSignedGil,
    tKind,
    tScope,
    tCategory,
    tRole,
    tStatus,
    tSource,
  } = i18n;

  const state = {
    me: null,
    view: "dashboard",
    overview: null,
    transactions: [],
    members: null,
    audits: [],
    deltas: [],
    submarines: null,
    settings: null,
    apiKeys: [],
    webhooks: [],
    users: [],
    inviteCode: "",
    inviteEnabled: false,
    clockOffsetSec: 0,
  };

  function syncClockOffset(serverUnix) {
    if (Number.isFinite(serverUnix) && serverUnix > 0) {
      state.clockOffsetSec = Math.round(serverUnix - Date.now() / 1000);
    }
  }

  function localTodayISO(d = new Date()) {
    if (!(d instanceof Date) || Number.isNaN(d.getTime())) {
      d = new Date();
    }
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, "0");
    const day = String(d.getDate()).padStart(2, "0");
    return `${y}-${m}-${day}`;
  }

  function getBrowserTimeZone() {
    let tz = "Local";
    try {
      tz = Intl.DateTimeFormat().resolvedOptions().timeZone || tz;
    } catch {
      // Fallback to UTC offset label only.
    }
    const offsetMin = -new Date().getTimezoneOffset();
    const sign = offsetMin >= 0 ? "+" : "-";
    const abs = Math.abs(offsetMin);
    const hh = String(Math.floor(abs / 60)).padStart(2, "0");
    const mm = String(abs % 60).padStart(2, "0");
    return `${tz} (UTC${sign}${hh}:${mm})`;
  }

  function fmtDateTime(isoStr) {
    if (!isoStr) return "-";
    const d = new Date(isoStr);
    if (Number.isNaN(d.getTime())) return isoStr;
    try {
      const locale = i18n.getLang?.() || undefined;
      return new Intl.DateTimeFormat(locale, {
        year: "numeric",
        month: "2-digit",
        day: "2-digit",
        hour: "2-digit",
        minute: "2-digit",
        hourCycle: "h23",
      }).format(d);
    } catch {
      return d.toLocaleString();
    }
  }

  function fmtUnixDateTime(unixSec) {
    if (!Number.isFinite(unixSec) || unixSec <= 0) return "-";
    return fmtDateTime(new Date(unixSec * 1000).toISOString());
  }

  async function copyText(val, okKey, failKey) {
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(val);
        toast(t(okKey));
        return;
      }
    } catch {
      // Fall through to execCommand fallback on plain HTTP origins.
    }
    const ta = document.createElement("textarea");
    ta.value = val;
    ta.className = "visually-hidden";
    document.body.append(ta);
    ta.focus();
    ta.select();
    let ok = false;
    try {
      ok = document.execCommand("copy");
    } finally {
      ta.remove();
    }
    toast(ok ? t(okKey) : t(failKey), ok ? "ok" : "error");
  }

  const $ = (id) => document.getElementById(id);

  function td(text, cls = "") {
    const cell = document.createElement("td");
    if (cls) cell.className = cls;
    cell.textContent = text ?? "";
    return cell;
  }

  function badge(text, variant = "") {
    const span = document.createElement("span");
    span.className = `badge ${variant}`.trim();
    span.textContent = text;
    return span;
  }

  function toast(msg, kind = "ok") {
    const region = $("toast-region");
    const box = document.createElement("div");
    box.className = `toast is-${kind}`;
    box.textContent = msg;
    region.append(box);
    setTimeout(() => box.remove(), 4200);
  }

  async function api(path, opts = {}) {
    const res = await fetch(path, {
      credentials: "same-origin",
      headers: {
        ...(opts.body && !(opts.body instanceof FormData) && typeof opts.body !== "string"
          ? { "Content-Type": "application/json" }
          : {}),
        ...(opts.headers || {}),
      },
      ...opts,
      body:
        opts.body && typeof opts.body === "object" && !(opts.body instanceof FormData)
          ? JSON.stringify(opts.body)
          : opts.body,
    });
    const text = await res.text();
    let data = null;
    try {
      data = text ? JSON.parse(text) : null;
    } catch {
      data = null;
    }
    if (!res.ok) {
      throw new Error((data && data.error) || `HTTP ${res.status}`);
    }
    return data;
  }

  // Accessible form validation matching :user-invalid state
  function setupFormAccessibility() {
    const syncAria = (el) => {
      if (!el.matches?.("input, select, textarea")) return;
      const invalid = el.matches(":user-invalid");
      el.setAttribute("aria-invalid", invalid ? "true" : "false");
      const errId = el.dataset.error;
      if (errId) {
        if (invalid) el.setAttribute("aria-describedby", errId);
        else el.removeAttribute("aria-describedby");
      }
    };
    document.querySelectorAll("input, select, textarea").forEach(syncAria);
    document.addEventListener("blur", (e) => syncAria(e.target), true);
    document.addEventListener("input", (e) => syncAria(e.target), true);
    document.addEventListener("invalid", (e) => syncAria(e.target), true);
  }

  function openDialog(id) {
    const d = $(id);
    if (d && !d.open) d.showModal();
  }

  function closeDialog(id) {
    const d = $(id);
    if (d && d.open) d.close();
  }

  document.querySelectorAll("dialog").forEach((d) => {
    d.addEventListener("close", () => {
      d.returnValue = "";
    });
  });

  document.addEventListener("click", (e) => {
    const closeId = e.target.closest("[data-close-dialog]")?.dataset.closeDialog;
    if (closeId) closeDialog(closeId);
    const gotoView = e.target.closest("[data-goto]")?.dataset.goto;
    if (gotoView) switchView(gotoView);
  });

  function applyRoleVisibility() {
    const me = state.me;
    const isAuth = Boolean(me && me.authenticated);
    const isAdmin = isAuth && me.role === "admin";
    const isWriter = isAuth && (me.role === "admin" || me.role === "officer");
    document.querySelectorAll(".admin-only").forEach((el) => {
      el.hidden = !isAdmin;
    });
    document.querySelectorAll(".writer-only").forEach((el) => {
      el.hidden = !isWriter;
    });
    document.querySelectorAll(".auth-only").forEach((el) => {
      el.hidden = !isAuth;
    });
  }

  function setAuthTab(tab) {
    const showReg = tab === "register" && Boolean(state.me?.registration_enabled);
    $("tab-login").classList.toggle("is-active", !showReg);
    $("tab-login").setAttribute("aria-selected", showReg ? "false" : "true");
    $("tab-register").classList.toggle("is-active", showReg);
    $("tab-register").setAttribute("aria-selected", showReg ? "true" : "false");
    $("login-form").hidden = showReg;
    $("register-form").hidden = !showReg;
    $("login-error").hidden = true;
    $("register-error").hidden = true;
  }

  function showAuthScreen(me) {
    $("app-shell").hidden = true;
    $("auth-screen").hidden = false;
    $("setup-form").hidden = !me.setup_required;
    $("auth-tabs").hidden = Boolean(me.setup_required) || !me.registration_enabled;
    $("tab-register").hidden = !me.registration_enabled;
    $("discord-login-btn").hidden = !me.discord_oauth_enabled;
    if (me.setup_required) {
      $("login-form").hidden = true;
      $("register-form").hidden = true;
    } else {
      setAuthTab("login");
    }
    updateShellChrome();
  }

  function updateShellChrome() {
    const me = state.me;
    if (!me) {
      document.title = t("meta.authTitle", { subtitle: t("auth.subtitle") });
      return;
    }
    if (!$("auth-screen").hidden) {
      document.title = t("meta.authTitle", { subtitle: t("auth.subtitle") });
      return;
    }
    $("sidebar-fc-name").textContent = me.fc_name || "CompanyLedger";
    $("sidebar-world").textContent = me.world || t("common.selfHostedLedger");
    $("current-user-label").textContent = me.authenticated
      ? (me.user || t("common.adminDefault"))
      : t("common.guest");
    $("current-role-badge").textContent = me.authenticated
      ? tRole(me.role)
      : tRole("readonly");
    $("auth-action-btn").textContent = me.authenticated ? t("auth.signOut") : t("auth.signIn");
    switchView(state.view);
  }

  async function bootstrap() {
    i18n.init();
    setupFormAccessibility();
    initTheme();
    document.title = t("meta.authTitle", { subtitle: t("auth.subtitle") });
    try {
      state.me = await api("/api/v1/auth/me");
      syncClockOffset(state.me.server_time_unix);
    } catch (err) {
      toast(t("toast.connectError", { err: err.message }), "error");
      return;
    }

    const me = state.me;
    if (me.setup_required || (!me.authenticated && !me.public_readonly)) {
      showAuthScreen(me);
      return;
    }

    $("auth-screen").hidden = true;
    $("app-shell").hidden = false;
    updateShellChrome();

    applyRoleVisibility();
    await refreshAll();
  }

  async function refreshAll() {
    try {
      const [overview, txResp, memResp, auditResp, deltaResp, subResp] = await Promise.all([
        api("/api/v1/overview"),
        api("/api/v1/transactions?limit=500"),
        api("/api/v1/members"),
        api("/api/v1/audits?limit=50"),
        api("/api/v1/chest/deltas?limit=50"),
        api("/api/v1/submarines"),
      ]);
      state.overview = overview;
      state.transactions = txResp.items || [];
      state.members = memResp;
      state.audits = auditResp.items || [];
      state.deltas = deltaResp.items || [];
      state.submarines = subResp;
      syncClockOffset(subResp?.server_time_unix);

      if (state.me?.authenticated && state.me.role === "admin") {
        const [settings, keysResp, hooksResp, usersResp, inviteResp] = await Promise.all([
          api("/api/v1/settings"),
          api("/api/v1/api-keys"),
          api("/api/v1/webhooks"),
          api("/api/v1/users"),
          api("/api/v1/invite-code"),
        ]);
        state.settings = settings;
        state.apiKeys = keysResp.items || [];
        state.webhooks = hooksResp.items || [];
        state.users = usersResp.items || [];
        state.inviteCode = inviteResp.invite_code || "";
        state.inviteEnabled = Boolean(inviteResp.enabled);
      } else {
        state.settings = null;
        state.apiKeys = [];
        state.webhooks = [];
        state.users = [];
        state.inviteCode = "";
        state.inviteEnabled = false;
      }

      renderAll();
    } catch (err) {
      toast(err.message, "error");
    }
  }

  function renderAll() {
    renderDashboard();
    renderLedger();
    renderMembers();
    renderAuditsAndDeltas();
    renderSubmarines();
    renderSettings();
  }

  function renderDashboard() {
    const ov = state.overview;
    if (!ov) return;
    $("sidebar-fc-name").textContent = ov.fc_name || "CompanyLedger";
    $("sidebar-world").textContent = ov.world || t("common.recordsCount", { count: ov.total_records });

    const cards = [
      { label: t("dash.kpi.totalAssets"), value: fmtGil(ov.total_assets_gil), note: t("dash.kpi.totalAssetsNote") },
      {
        label: t("dash.kpi.chestBalance"),
        value: fmtGil(ov.chest_balance_gil),
        note: ov.last_transaction_date ? t("dash.kpi.lastEntry", { date: ov.last_transaction_date }) : t("dash.kpi.noEntries"),
      },
      {
        label: t("dash.kpi.memberDeposits"),
        value: fmtGil(ov.member_deposits_gil),
        note: t("dash.kpi.contributingMembers", { count: ov.contributing_members }),
      },
      {
        label: t("dash.kpi.outstandingLoans"),
        value: fmtGil(ov.outstanding_loans_gil),
        note: ov.active_loan_count === 0 ? t("dash.kpi.allLoansClear") : t("dash.kpi.activeLoansCount", { count: ov.active_loan_count }),
      },
    ];
    const grid = $("kpi-grid");
    grid.replaceChildren();
    cards.forEach((c) => {
      const card = document.createElement("div");
      card.className = "kpi-card";
      const lbl = document.createElement("div");
      lbl.className = "kpi-label";
      lbl.textContent = c.label;
      const val = document.createElement("div");
      val.className = "kpi-value";
      val.textContent = c.value;
      const note = document.createElement("div");
      note.className = "kpi-note";
      note.textContent = c.note;
      card.append(lbl, val, note);
      grid.append(card);
    });

    const recon = $("recon-strip");
    recon.replaceChildren();
    const parts = [
      t("dash.recon.opIncome", { val: fmtGil(ov.operating_income_gil) }),
      t("dash.recon.opExpense", { val: fmtGil(ov.operating_expense_gil) }),
      t("dash.recon.netOp", { val: fmtSignedGil(ov.net_operating_gil) }),
      t("dash.recon.housingSub", { val: fmtGil(ov.housing_sub_net_gil) }),
    ];
    parts.forEach((txt) => {
      const span = document.createElement("span");
      span.textContent = txt;
      recon.append(span);
    });
    recon.append(badge(t(ov.reconciliation_ok ? "dash.recon.ok" : "dash.recon.mismatch"), ov.reconciliation_ok ? "badge-ok" : "badge-bad"));

    window.CompanyLedgerCharts.renderBalanceChart($("chart-balance"), ov.balance_history || []);
    window.CompanyLedgerCharts.renderExpenseChart($("chart-expenses"), ov.expense_breakdown || []);

    const auditBox = $("dashboard-audit-box");
    auditBox.replaceChildren();
    if (!ov.latest_audit) {
      const p = document.createElement("p");
      p.className = "muted text-sm";
      p.textContent = t("dash.audit.empty");
      auditBox.append(p);
    } else {
      const a = ov.latest_audit;
      const row1 = document.createElement("div");
      row1.className = "copy-row";
      row1.append(
        badge(tStatus(a.status), a.variance_gil === 0 ? "badge-ok" : "badge-warn"),
        document.createTextNode(` ${t("dash.audit.by", { date: a.audited_at ? fmtDateTime(a.audited_at) : a.audit_date, actor: a.audited_by })}`)
      );
      const p = document.createElement("p");
      p.className = "mt-2 text-sm";
      p.textContent = t("dash.audit.line", {
        actual: fmtGil(a.actual_gil),
        expected: fmtGil(a.expected_gil),
        variance: fmtSignedGil(a.variance_gil),
      });
      auditBox.append(row1, p);
    }

    const subBox = $("dashboard-subs-box");
    subBox.replaceChildren();
    const subData = state.submarines;
    if (!subData) {
      subBox.textContent = t("dash.subs.empty");
    } else {
      const p1 = document.createElement("p");
      p1.className = "text-sm";
      p1.textContent = t("dash.subs.line", {
        pct: subData.roi.roi_percent.toFixed(1),
        net: fmtSignedGil(subData.roi.net_profit_gil),
        count: subData.fleet.length,
      });
      const p2 = document.createElement("p");
      p2.className = "text-sm muted";
      p2.textContent = subData.stock
        ? t("dash.subs.stockLine", {
          mrm: subData.stock.total_mrm,
          repairs: subData.stock.full_repairs_left,
          cer: subData.stock.total_ceruleum,
          status: tStatus(subData.stock.restock_status),
        })
        : t("dash.subs.stockAwait");
      subBox.append(p1, p2);
    }

    const recentBody = $("dashboard-recent-body");
    recentBody.replaceChildren();
    state.transactions.slice(0, 10).forEach((tx) => {
      const tr = document.createElement("tr");
      tr.append(
        td(tx.tx_date),
        td(tKind(tx.kind)),
        td(tCategory(tx.category)),
        td(tScope(tx.scope)),
        td(tx.member_name || "-"),
        td(fmtSignedGil(tx.chest_flow_gil), `num ${tx.chest_flow_gil >= 0 ? "text-pos" : "text-neg"}`),
        td(fmtGil(tx.chest_balance_gil), "num"),
        td(tx.details || "-")
      );
      recentBody.append(tr);
    });
  }

  function renderLedger() {
    const q = ($("ledger-search").value || "").trim().toLowerCase();
    const kind = $("ledger-kind-filter").value;
    const scope = $("ledger-scope-filter").value;

    const filtered = state.transactions.filter((tx) => {
      if (kind && tx.kind !== kind) return false;
      if (scope && tx.scope !== scope) return false;
      if (q) {
        const hay = `${tx.tx_date} ${tx.kind} ${tKind(tx.kind)} ${tx.category} ${tCategory(tx.category)} ${tx.scope} ${tScope(tx.scope)} ${tx.member_name} ${tx.details}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });

    const isAdmin = state.me?.authenticated && (state.me.role === "admin" || state.me.role === "officer");
    const body = $("ledger-body");
    body.replaceChildren();
    filtered.forEach((tx) => {
      const tr = document.createElement("tr");
      tr.append(
        td(tx.tx_date),
        td(tKind(tx.kind)),
        td(tCategory(tx.category)),
        td(tScope(tx.scope)),
        td(tx.member_name || "-"),
        td(fmtGil(tx.amount_gil), "num"),
        td(fmtSignedGil(tx.chest_flow_gil), `num ${tx.chest_flow_gil >= 0 ? "text-pos" : "text-neg"}`),
        td(fmtGil(tx.chest_balance_gil), "num"),
        td(tSource(tx.source)),
        td(tx.details || "-")
      );
      if (isAdmin) {
        const act = document.createElement("td");
        const del = document.createElement("button");
        del.type = "button";
        del.className = "btn btn-danger btn-sm";
        del.textContent = t("common.delete");
        del.addEventListener("click", async () => {
          try {
            await api(`/api/v1/transactions/${tx.id}`, { method: "DELETE" });
            toast(t("toast.txDeleted"));
            await refreshAll();
          } catch (err) {
            toast(err.message, "error");
          }
        });
        act.append(del);
        tr.append(act);
      }
      body.append(tr);
    });
    $("ledger-count").textContent = t("ledger.countSummary", {
      shown: filtered.length,
      total: state.transactions.length,
    });
  }

  function renderMembers() {
    const m = state.members;
    if (!m) return;

    const dl = $("member-suggestions");
    dl.replaceChildren();
    m.members.forEach((mem) => {
      const opt = document.createElement("option");
      opt.value = mem.name;
      dl.append(opt);
    });

    const body = $("members-body");
    body.replaceChildren();
    m.members.forEach((mem) => {
      const tr = document.createElement("tr");
      const shareCell = document.createElement("td");
      const wrap = document.createElement("div");
      wrap.className = "share-bar-wrap";
      const bar = document.createElement("div");
      bar.className = "share-bar";
      const fill = document.createElement("div");
      fill.className = "share-bar-fill";
      fill.style.width = `${Math.min(100, mem.share_percent)}%`;
      bar.append(fill);
      const lbl = document.createElement("span");
      lbl.className = "text-sm";
      lbl.textContent = `${mem.share_percent.toFixed(1)}%`;
      wrap.append(bar, lbl);
      shareCell.append(wrap);

      const stCell = document.createElement("td");
      stCell.append(badge(tStatus(mem.status), mem.arrears_gil > 0 ? "badge-warn" : "badge-ok"));

      tr.append(
        td(mem.name),
        td(fmtGil(mem.total_deposit_gil), "num"),
        shareCell,
        td(fmtGil(mem.borrowed_gil), "num"),
        td(fmtGil(mem.repaid_gil), "num"),
        td(fmtGil(mem.arrears_gil), "num"),
        stCell
      );
      body.append(tr);
    });

    const loansBox = $("active-loans-box");
    loansBox.replaceChildren();
    if (!m.active_loans || m.active_loans.length === 0) {
      loansBox.append(badge(t("members.loansEmpty"), "badge-ok"));
    } else {
      const list = document.createElement("div");
      list.className = "stack";
      m.active_loans.forEach((l) => {
        const item = document.createElement("div");
        item.className = "sub-card";
        const head = document.createElement("strong");
        head.textContent = t("members.loanHead", { member: l.member, owed: fmtGil(l.total_owed_gil) });
        const sub = document.createElement("span");
        sub.className = "text-sm muted";
        sub.textContent = t("members.loanSub", {
          principal: fmtGil(l.principal_gil),
          due: l.due_date,
          days: l.overdue_days,
        });
        item.append(head, sub);
        list.append(item);
      });
      loansBox.append(list);
    }
  }

  function renderAuditsAndDeltas() {
    const abody = $("audits-body");
    abody.replaceChildren();
    state.audits.forEach((a) => {
      const tr = document.createElement("tr");
      const stCell = document.createElement("td");
      stCell.append(badge(tStatus(a.status), a.variance_gil === 0 ? "badge-ok" : "badge-warn"));
      tr.append(
        td(a.audited_at ? fmtDateTime(a.audited_at) : a.audit_date),
        td(a.audited_by),
        td(fmtGil(a.actual_gil), "num"),
        td(fmtGil(a.expected_gil), "num"),
        td(fmtSignedGil(a.variance_gil), `num ${a.variance_gil === 0 ? "text-pos" : "text-neg"}`),
        stCell,
        td(a.notes || "-")
      );
      abody.append(tr);
    });

    const isWriter = state.me?.authenticated && (state.me.role === "admin" || state.me.role === "officer");
    const dbody = $("deltas-body");
    dbody.replaceChildren();
    state.deltas.forEach((d) => {
      const tr = document.createElement("tr");
      const actCell = document.createElement("td");
      if (d.linked_transaction_id) {
        actCell.append(badge(t("audits.linkedId", { id: d.linked_transaction_id }), "badge-info"));
      } else if (isWriter) {
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = "btn btn-secondary btn-sm";
        btn.textContent = t("audits.logTxBtn");
        btn.addEventListener("click", () => openTxFromDelta(d));
        actCell.append(btn);
      } else {
        actCell.textContent = t("audits.unlinked");
      }
      tr.append(
        td(fmtDateTime(d.observed_at)),
        td(fmtSignedGil(d.delta_gil), `num ${d.delta_gil >= 0 ? "text-pos" : "text-neg"}`),
        td(fmtGil(d.new_gil), "num"),
        td(d.observed_by || "-"),
        actCell
      );
      dbody.append(tr);
    });
  }

  function formatCountdown(returnUnix) {
    if (!returnUnix) return { ready: false, text: t("subs.status.idle") };
    const nowUnix = Math.floor(Date.now() / 1000) + (state.clockOffsetSec || 0);
    const diff = returnUnix - nowUnix;
    if (diff <= 0) return { ready: true, text: t("subs.status.ready") };
    const totalMins = Math.max(1, Math.ceil(diff / 60));
    const days = Math.floor(totalMins / 1440);
    const hrs = Math.floor((totalMins % 1440) / 60);
    const mins = totalMins % 60;
    if (days >= 1) return { ready: false, text: t("subs.countdown.days", { d: days, h: String(hrs).padStart(2, "0") }) };
    if (hrs >= 1) return { ready: false, text: t("subs.countdown.hours", { h: hrs, m: String(mins).padStart(2, "0") }) };
    return { ready: false, text: t("subs.countdown.mins", { m: mins }) };
  }

  function renderSubmarines() {
    const s = state.submarines;
    if (!s) return;

    $("subs-tz-badge").textContent = t("subs.tzBadge", { tz: getBrowserTimeZone() });

    const roiGrid = $("subs-roi-grid");
    roiGrid.replaceChildren();
    [
      { label: t("subs.capex"), value: fmtGil(s.roi.capex_gil), note: t("subs.capexNote", { count: s.roi.expense_entries }) },
      { label: t("subs.revenue"), value: fmtGil(s.roi.revenue_gil), note: t("subs.revenueNote", { count: s.roi.income_entries }) },
      { label: t("subs.net"), value: fmtSignedGil(s.roi.net_profit_gil), note: s.roi.net_profit_gil >= 0 ? t("subs.netEven") : t("subs.netProgress") },
      { label: t("subs.roi"), value: `${s.roi.roi_percent.toFixed(1)}%`, note: t("subs.roiNote") },
    ].forEach((c) => {
      const card = document.createElement("div");
      card.className = "kpi-card";
      const lbl = document.createElement("div");
      lbl.className = "kpi-label";
      lbl.textContent = c.label;
      const val = document.createElement("div");
      val.className = "kpi-value";
      val.textContent = c.value;
      const note = document.createElement("div");
      note.className = "kpi-note";
      note.textContent = c.note;
      card.append(lbl, val, note);
      roiGrid.append(card);
    });

    const pill = $("subs-stock-pill");
    if (s.stock) {
      pill.textContent = t("subs.stockPill", {
        mrm: s.stock.total_mrm,
        repairs: s.stock.full_repairs_left,
        cer: s.stock.total_ceruleum,
        status: tStatus(s.stock.restock_status),
      });
      pill.className = `badge ${s.stock.total_mrm < 200 ? "badge-warn" : "badge-ok"}`;
    } else {
      pill.textContent = t("subs.stockAwaitLong");
      pill.className = "badge";
    }

    const fleetGrid = $("subs-fleet-grid");
    fleetGrid.replaceChildren();
    if (!s.fleet || s.fleet.length === 0) {
      const p = document.createElement("p");
      p.className = "muted text-sm";
      p.textContent = t("subs.fleetEmpty");
      fleetGrid.append(p);
    } else {
      s.fleet.forEach((sub) => {
        const card = document.createElement("div");
        card.className = "sub-card";
        const top = document.createElement("div");
        top.className = "copy-row";
        const title = document.createElement("strong");
        title.textContent = t("subs.slotTitle", { slot: sub.slot_index, name: sub.name, rank: sub.rank });
        const status = formatCountdown(sub.return_time_unix);
        const stBadge = badge(status.text, status.ready ? "badge-ok" : "badge-info");
        stBadge.dataset.returnUnix = String(sub.return_time_unix || 0);
        top.append(title, stBadge);

        const meta = document.createElement("div");
        meta.className = "text-sm muted";
        meta.textContent = t("subs.slotMeta", { build: sub.build_code, route: sub.route_code });

        const timeRow = document.createElement("div");
        timeRow.className = "sub-meta-row";
        if (sub.return_time_unix > 0) {
          const retEl = document.createElement("span");
          retEl.textContent = t("subs.slotReturn", { time: fmtUnixDateTime(sub.return_time_unix) });
          timeRow.append(retEl);
        }
        if (sub.updated_at) {
          const syncEl = document.createElement("span");
          syncEl.textContent = t("subs.slotSynced", { time: fmtDateTime(sub.updated_at) });
          timeRow.append(syncEl);
        }

        const sal = document.createElement("div");
        sal.className = "text-sm";
        sal.textContent = t("subs.slotSalvage", {
          sal: fmtGil(sub.salvaged_accessories_gil),
          total: fmtGil(sub.total_vendor_gil),
        });
        card.append(top, meta, timeRow, sal);
        fleetGrid.append(card);
      });
    }

    const vbody = $("voyages-body");
    vbody.replaceChildren();
    (s.recent_voyages || []).forEach((v) => {
      const lootSummary = (v.loot || []).map((l) => `${l.quantity}x ${l.name}`).join(", ") || "-";
      const tr = document.createElement("tr");
      tr.append(
        td(fmtDateTime(v.completed_at)),
        td(v.submarine_name),
        td(v.route_code),
        td(fmtGil(v.salvaged_accessories_gil), "num"),
        td(fmtGil(v.total_vendor_gil), "num"),
        td(lootSummary)
      );
      vbody.append(tr);
    });
  }

  function openUserEditDialog(u) {
    $("edit-user-id").value = String(u.id);
    $("edit-user-username").value = u.username;
    $("edit-user-character").value = u.character_name || "";
    $("edit-user-role").value = u.role || "member";
    $("edit-user-active").checked = Boolean(u.is_active);
    $("edit-user-password").value = "";
    $("edit-user-error").hidden = true;
    openDialog("user-edit-dialog");
  }

  function renderSettings() {
    if (!state.settings) return;
    $("set-fc-name").value = state.settings.fc_name || "";
    $("set-world").value = state.settings.world || "";
    $("set-loan-bps").value = String(state.settings.default_loan_daily_bps ?? 1000);
    $("set-public-readonly").checked = Boolean(state.settings.public_readonly);

    const kbody = $("apikeys-body");
    kbody.replaceChildren();
    state.apiKeys.forEach((k) => {
      const tr = document.createElement("tr");
      const st = badge(tStatus(k.revoked_at ? "Revoked" : "Active"), k.revoked_at ? "badge-bad" : "badge-ok");
      const act = document.createElement("td");
      if (!k.revoked_at) {
        const rev = document.createElement("button");
        rev.type = "button";
        rev.className = "btn btn-danger btn-sm";
        rev.textContent = t("common.revoke");
        rev.addEventListener("click", async () => {
          try {
            await api(`/api/v1/api-keys/${k.id}`, { method: "DELETE" });
            toast(t("toast.keyRevoked"));
            await refreshAll();
          } catch (err) {
            toast(err.message, "error");
          }
        });
        act.append(rev);
      }
      tr.append(
        td(k.label),
        td(k.scope),
        td(k.key_prefix),
        td(k.last_used_at ? fmtDateTime(k.last_used_at) : t("common.never")),
        st,
        act
      );
      kbody.append(tr);
    });

    const wbody = $("webhooks-body");
    wbody.replaceChildren();
    state.webhooks.forEach((w) => {
      const tr = document.createElement("tr");
      const triggers = [
        w.notify_on_audit && t("settings.whTriggerAudit"),
        w.notify_on_tx && t("settings.whTriggerTx"),
        w.notify_on_delta && t("settings.whTriggerDelta", { min: w.min_delta_gil }),
      ].filter(Boolean).join(", ") || t("common.none");
      const act = document.createElement("td");
      const del = document.createElement("button");
      del.type = "button";
      del.className = "btn btn-danger btn-sm";
      del.textContent = t("common.remove");
      del.addEventListener("click", async () => {
        try {
          await api(`/api/v1/webhooks/${w.id}`, { method: "DELETE" });
          toast(t("toast.webhookRemoved"));
          await refreshAll();
        } catch (err) {
          toast(err.message, "error");
        }
      });
      act.append(del);
      tr.append(td(w.name), td(w.masked_url), td(triggers), act);
      wbody.append(tr);
    });

    const invBadge = $("invite-status-badge");
    invBadge.textContent = t(state.inviteEnabled ? "settings.inviteEnabled" : "settings.inviteDisabled");
    invBadge.className = `badge ${state.inviteEnabled ? "badge-ok" : "badge-warn"}`;
    $("invite-code-box").hidden = !state.inviteEnabled || !state.inviteCode;
    $("invite-code-value").textContent = state.inviteCode || "";
    $("btn-disable-invite").hidden = !state.inviteEnabled;

    const ubody = $("users-body");
    ubody.replaceChildren();
    state.users.forEach((u) => {
      const tr = document.createElement("tr");
      const st = badge(t(u.is_active ? "status.active" : "status.disabled"), u.is_active ? "badge-ok" : "badge-bad");
      const act = document.createElement("td");
      const row = document.createElement("div");
      row.className = "action-row";

      const editBtn = document.createElement("button");
      editBtn.type = "button";
      editBtn.className = "btn btn-secondary btn-sm";
      editBtn.textContent = t("settings.userEdit");
      editBtn.addEventListener("click", () => openUserEditDialog(u));
      row.append(editBtn);

      if (!state.me?.user_id || state.me.user_id !== u.id) {
        const delBtn = document.createElement("button");
        delBtn.type = "button";
        delBtn.className = "btn btn-danger btn-sm";
        delBtn.textContent = t("common.delete");
        delBtn.addEventListener("click", async () => {
          try {
            await api(`/api/v1/users/${u.id}`, { method: "DELETE" });
            toast(t("toast.userDeleted"));
            await refreshAll();
          } catch (err) {
            toast(err.message, "error");
          }
        });
        row.append(delBtn);
      }

      act.append(row);
      tr.append(
        td(u.username),
        td(u.character_name || "-"),
        td(tRole(u.role)),
        st,
        td(u.last_login_at ? fmtDateTime(u.last_login_at) : t("common.never")),
        act
      );
      ubody.append(tr);
    });
  }

  function switchView(name) {
    if (name === "settings" && !(state.me?.authenticated && state.me.role === "admin")) {
      name = "dashboard";
    }
    state.view = name;
    document.querySelectorAll(".nav-item").forEach((btn) => {
      btn.classList.toggle("is-active", btn.dataset.view === name);
    });
    document.querySelectorAll(".view-section").forEach((sec) => {
      sec.hidden = sec.id !== `view-${name}`;
    });
    const titleKey = `view.${name}.title`;
    const subKey = `view.${name}.sub`;
    const titleText = t(titleKey);
    $("page-title").textContent = titleText;
    $("page-subtitle").textContent = t(subKey);
    const brand = state.overview?.fc_name || state.me?.fc_name || "CompanyLedger";
    document.title = t("meta.pageTitle", { page: titleText, brand });
  }

  function syncTxDialogFields() {
    const kind = $("tx-kind").value;
    const needsMember = kind === "deposit" || kind === "loan" || kind === "repayment";
    $("tx-member-field").hidden = !needsMember;
    $("tx-category-field").hidden = kind !== "income" && kind !== "expense";
    $("tx-nointerest-field").hidden = kind !== "loan";
  }

  function openTxFromDelta(delta) {
    $("tx-delta-id").value = String(delta.id);
    $("tx-kind").value = delta.delta_gil >= 0 ? "income" : "expense";
    syncTxDialogFields();
    $("tx-category").value = delta.delta_gil >= 0 ? "Market Board / Crafting" : "Consumables Buying";
    const obsDate = delta.observed_at ? localTodayISO(new Date(delta.observed_at)) : "";
    $("tx-date").value = obsDate || localTodayISO();
    $("tx-amount").value = String(Math.abs(delta.delta_gil));
    $("tx-details").value = t("audits.deltaDetailsPrefix", { delta: fmtSignedGil(delta.delta_gil) });
    openDialog("tx-dialog");
  }

  function initTheme() {
    const saved = localStorage.getItem("cl_theme");
    if (saved === "light" || saved === "dark") {
      document.documentElement.dataset.theme = saved;
    }
    $("theme-toggle").addEventListener("click", () => {
      const cur = document.documentElement.dataset.theme || "dark";
      const next = cur === "dark" ? "light" : "dark";
      document.documentElement.dataset.theme = next;
      localStorage.setItem("cl_theme", next);
    });
  }

  function syncPasswordToggleLabels() {
    document.querySelectorAll("[data-toggle-password]").forEach((btn) => {
      const input = $(btn.dataset.togglePassword);
      if (!input) return;
      const shown = input.type === "text";
      btn.textContent = t(shown ? "auth.hidePassword" : "auth.showPassword");
      btn.setAttribute("aria-pressed", shown ? "true" : "false");
    });
  }

  document.addEventListener("click", (e) => {
    const pwBtn = e.target.closest("[data-toggle-password]");
    if (!pwBtn) return;
    const input = $(pwBtn.dataset.togglePassword);
    if (!input) return;
    input.type = input.type === "password" ? "text" : "password";
    syncPasswordToggleLabels();
  });

  // Event bindings
  i18n.onChange(() => {
    updateShellChrome();
    syncPasswordToggleLabels();
    renderAll();
  });

  document.querySelectorAll(".nav-item").forEach((btn) => {
    btn.addEventListener("click", () => switchView(btn.dataset.view));
  });

  $("btn-refresh").addEventListener("click", refreshAll);

  $("tab-login").addEventListener("click", () => setAuthTab("login"));
  $("tab-register").addEventListener("click", () => setAuthTab("register"));

  $("auth-action-btn").addEventListener("click", async () => {
    if (state.me?.authenticated) {
      await api("/api/v1/auth/logout", { method: "POST" });
      await bootstrap();
    } else if (state.me) {
      showAuthScreen(state.me);
    }
  });

  $("setup-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("setup-error").hidden = true;
    try {
      await api("/api/v1/auth/setup", {
        method: "POST",
        body: {
          fc_name: $("setup-fc-name").value,
          world: $("setup-world").value,
          password: $("setup-password").value,
        },
      });
      $("setup-password").value = "";
      toast(t("toast.serverInit"));
      await bootstrap();
    } catch (err) {
      $("setup-error").textContent = err.message;
      $("setup-error").hidden = false;
    }
  });

  $("login-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("login-error").hidden = true;
    try {
      await api("/api/v1/auth/login", {
        method: "POST",
        body: {
          username: $("login-username").value.trim(),
          password: $("login-password").value,
        },
      });
      $("login-password").value = "";
      await bootstrap();
    } catch (err) {
      $("login-error").textContent = err.message;
      $("login-error").hidden = false;
    }
  });

  $("register-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("register-error").hidden = true;
    try {
      await api("/api/v1/auth/register", {
        method: "POST",
        body: {
          invite_code: $("reg-invite").value.trim(),
          username: $("reg-username").value.trim(),
          character_name: $("reg-character").value.trim(),
          password: $("reg-password").value,
        },
      });
      $("register-form").reset();
      toast(t("toast.registered"));
      await bootstrap();
    } catch (err) {
      $("register-error").textContent = err.message;
      $("register-error").hidden = false;
    }
  });

  $("btn-account").addEventListener("click", () => {
    const me = state.me;
    if (!me?.authenticated) return;
    const isOAuthOnly = me.username !== "admin" && !(me.user_id > 0);
    $("profile-oauth-note").hidden = !isOAuthOnly;
    $("profile-local-forms").hidden = isOAuthOnly;
    $("profile-form-error").hidden = true;
    $("password-form-error").hidden = true;
    if (!isOAuthOnly) {
      const isBuiltinAdmin = me.username === "admin";
      $("prof-username").value = isBuiltinAdmin ? "admin" : (me.username || "");
      $("prof-username").disabled = isBuiltinAdmin;
      $("prof-admin-hint").hidden = !isBuiltinAdmin;
      $("prof-character").value = me.character_name || "";
      $("pw-current").value = "";
      $("pw-new").value = "";
    }
    openDialog("profile-dialog");
  });

  $("profile-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("profile-form-error").hidden = true;
    try {
      const updated = await api("/api/v1/auth/profile", {
        method: "PUT",
        body: {
          username: $("prof-username").disabled ? "admin" : $("prof-username").value.trim(),
          character_name: $("prof-character").value.trim(),
        },
      });
      state.me.username = updated.username;
      state.me.character_name = updated.character_name;
      state.me.user = updated.user;
      updateShellChrome();
      toast(t("toast.profileSaved"));
      closeDialog("profile-dialog");
      await refreshAll();
    } catch (err) {
      $("profile-form-error").textContent = err.message;
      $("profile-form-error").hidden = false;
    }
  });

  $("password-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("password-form-error").hidden = true;
    try {
      await api("/api/v1/auth/password", {
        method: "POST",
        body: {
          current_password: $("pw-current").value,
          new_password: $("pw-new").value,
        },
      });
      $("pw-current").value = "";
      $("pw-new").value = "";
      toast(t("toast.passwordChanged"));
      closeDialog("profile-dialog");
    } catch (err) {
      $("password-form-error").textContent = err.message;
      $("password-form-error").hidden = false;
    }
  });

  $("btn-quick-tx").addEventListener("click", () => {
    $("tx-delta-id").value = "";
    $("tx-form").reset();
    $("tx-date").value = localTodayISO();
    syncTxDialogFields();
    openDialog("tx-dialog");
  });

  $("tx-kind").addEventListener("change", syncTxDialogFields);

  $("tx-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("tx-form-error").hidden = true;
    const deltaID = parseInt($("tx-delta-id").value, 10);
    try {
      await api("/api/v1/transactions", {
        method: "POST",
        body: {
          kind: $("tx-kind").value,
          scope: $("tx-scope").value,
          member_name: $("tx-member").value,
          category: $("tx-category").value,
          tx_date: $("tx-date").value,
          amount_gil: parseInt($("tx-amount").value, 10),
          no_interest_days: parseInt($("tx-nointerest").value || "0", 10),
          details: $("tx-details").value,
          delta_id: Number.isFinite(deltaID) && deltaID > 0 ? deltaID : null,
        },
      });
      closeDialog("tx-dialog");
      toast(t("toast.txSaved"));
      await refreshAll();
    } catch (err) {
      $("tx-form-error").textContent = err.message;
      $("tx-form-error").hidden = false;
    }
  });

  const openAuditModal = () => {
    $("audit-form").reset();
    $("audit-date").value = localTodayISO();
    $("audit-by").value = state.me?.user || t("common.adminDefault");
    openDialog("audit-dialog");
  };
  $("btn-quick-audit").addEventListener("click", openAuditModal);
  $("btn-audits-new").addEventListener("click", openAuditModal);

  $("audit-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("audit-form-error").hidden = true;
    try {
      const saved = await api("/api/v1/audits", {
        method: "POST",
        body: {
          actual_gil: parseInt($("audit-actual").value, 10),
          audited_by: $("audit-by").value,
          audit_date: $("audit-date").value,
          notes: $("audit-notes").value,
        },
      });
      closeDialog("audit-dialog");
      toast(t("toast.auditSaved", {
        status: tStatus(saved.status),
        variance: fmtSignedGil(saved.variance_gil),
      }));
      await refreshAll();
    } catch (err) {
      $("audit-form-error").textContent = err.message;
      $("audit-form-error").hidden = false;
    }
  });

  $("btn-add-member").addEventListener("click", () => {
    $("member-form").reset();
    openDialog("member-dialog");
  });

  $("member-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("member-form-error").hidden = true;
    try {
      await api("/api/v1/members", {
        method: "POST",
        body: {
          character_name: $("mem-name").value,
          discord_user_id: $("mem-discord").value,
          role: $("mem-role").value,
          is_active: true,
        },
      });
      closeDialog("member-dialog");
      toast(t("toast.memberSaved"));
      await refreshAll();
    } catch (err) {
      $("member-form-error").textContent = err.message;
      $("member-form-error").hidden = false;
    }
  });

  $("btn-import-csv").addEventListener("click", () => {
    $("import-form").reset();
    openDialog("import-dialog");
  });

  $("import-file").addEventListener("change", async (e) => {
    const file = e.target.files?.[0];
    if (file) $("import-text").value = await file.text();
  });

  $("import-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    $("import-form-error").hidden = true;
    const csv = $("import-text").value;
    if (!csv.trim()) {
      $("import-form-error").textContent = t("importDlg.emptyError");
      $("import-form-error").hidden = false;
      return;
    }
    try {
      const res = await api("/api/v1/import/csv", {
        method: "POST",
        body: { csv },
      });
      closeDialog("import-dialog");
      toast(t("toast.csvImported", { imported: res.imported, skipped: res.skipped }));
      await refreshAll();
    } catch (err) {
      $("import-form-error").textContent = err.message;
      $("import-form-error").hidden = false;
    }
  });

  $("ledger-search").addEventListener("input", renderLedger);
  $("ledger-kind-filter").addEventListener("change", renderLedger);
  $("ledger-scope-filter").addEventListener("change", renderLedger);

  $("settings-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    try {
      await api("/api/v1/settings", {
        method: "PUT",
        body: {
          fc_name: $("set-fc-name").value,
          world: $("set-world").value,
          default_loan_daily_bps: parseInt($("set-loan-bps").value, 10),
          public_readonly: $("set-public-readonly").checked,
        },
      });
      toast(t("toast.settingsUpdated"));
      await refreshAll();
    } catch (err) {
      toast(err.message, "error");
    }
  });

  $("apikey-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    try {
      const res = await api("/api/v1/api-keys", {
        method: "POST",
        body: { label: $("apikey-label").value, scope: $("apikey-scope").value },
      });
      $("apikey-label").value = "";
      $("new-apikey-value").textContent = res.plaintext_key;
      $("new-apikey-banner").hidden = false;
      toast(t("toast.keyCreated"));
      await refreshAll();
    } catch (err) {
      toast(err.message, "error");
    }
  });

  $("btn-copy-apikey").addEventListener("click", () => {
    copyText($("new-apikey-value").textContent || "", "toast.keyCopied", "toast.keyCopyFail");
  });

  $("btn-copy-invite").addEventListener("click", () => {
    copyText($("invite-code-value").textContent || "", "toast.inviteCopied", "toast.inviteCopyFail");
  });

  $("btn-rotate-invite").addEventListener("click", async () => {
    try {
      const res = await api("/api/v1/invite-code/rotate", { method: "POST" });
      state.inviteCode = res.invite_code || "";
      state.inviteEnabled = Boolean(res.enabled);
      renderSettings();
      toast(t("toast.inviteRotated"));
    } catch (err) {
      toast(err.message, "error");
    }
  });

  $("btn-disable-invite").addEventListener("click", async () => {
    try {
      await api("/api/v1/invite-code", { method: "DELETE" });
      state.inviteCode = "";
      state.inviteEnabled = false;
      renderSettings();
      toast(t("toast.inviteDisabled"));
    } catch (err) {
      toast(err.message, "error");
    }
  });

  $("user-create-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    try {
      await api("/api/v1/users", {
        method: "POST",
        body: {
          username: $("user-new-username").value.trim(),
          character_name: $("user-new-character").value.trim(),
          password: $("user-new-password").value,
          role: $("user-new-role").value,
        },
      });
      $("user-create-form").reset();
      toast(t("toast.userCreated"));
      await refreshAll();
    } catch (err) {
      toast(err.message, "error");
    }
  });

  $("user-edit-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("edit-user-error").hidden = true;
    const id = parseInt($("edit-user-id").value, 10);
    try {
      await api(`/api/v1/users/${id}`, {
        method: "PUT",
        body: {
          character_name: $("edit-user-character").value.trim(),
          role: $("edit-user-role").value,
          is_active: $("edit-user-active").checked,
          new_password: $("edit-user-password").value,
        },
      });
      $("edit-user-password").value = "";
      closeDialog("user-edit-dialog");
      toast(t("toast.userUpdated"));
      await refreshAll();
    } catch (err) {
      $("edit-user-error").textContent = err.message;
      $("edit-user-error").hidden = false;
    }
  });

  $("webhook-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    try {
      await api("/api/v1/webhooks", {
        method: "POST",
        body: {
          name: $("wh-name").value,
          url: $("wh-url").value,
          notify_on_audit: $("wh-audit").checked,
          notify_on_tx: $("wh-tx").checked,
          notify_on_delta: $("wh-delta").checked,
          min_delta_gil: parseInt($("wh-mindelta").value || "100000", 10),
        },
      });
      $("wh-name").value = "";
      $("wh-url").value = "";
      toast(t("toast.webhookAdded"));
      await refreshAll();
    } catch (err) {
      toast(err.message, "error");
    }
  });

  // Live countdown ticker for submarine return timers
  setInterval(() => {
    document.querySelectorAll("[data-return-unix]").forEach((el) => {
      const unix = parseInt(el.dataset.returnUnix || "0", 10);
      if (!unix) return;
      const st = formatCountdown(unix);
      el.textContent = st.text;
      el.className = `badge ${st.ready ? "badge-ok" : "badge-info"}`;
    });
  }, 5000);

  bootstrap();
})();
