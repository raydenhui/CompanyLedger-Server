(() => {
  const i18n = window.CompanyLedgerI18n;
  const {
    t,
    formatNumber,
    fmtGil,
    fmtSignedGil,
    tKind,
    tScope,
    tCategory,
    tRole,
    tStatus,
    tSource,
  } = i18n;

  const VIEWS = ["overview", "treasury", "workshop", "members", "settings"];

  const state = {
    me: null,
    activeFcId: parseInt(localStorage.getItem("cl_fc_id") || "0", 10) || 0,
    fcs: [],
    categories: [],
    funds: [],
    view: "overview",
    treasuryTab: "ledger",
    settingsTab: "general",
    overview: null,
    mySummary: null,
    transactions: [],
    members: null,
    audits: [],
    deltas: [],
    submissions: [],
    submarines: null,
    resources: [],
    settings: null,
    apiKeys: [],
    webhooks: [],
    users: [],
    inviteCode: "",
    inviteEnabled: false,
    clockOffsetSec: 0,
  };

  let txEditOriginal = null;

  const $ = (id) => document.getElementById(id);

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
      // Fallback to UTC offset only.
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

  function parseGilShorthand(raw, { allowZero = false } = {}) {
    if (raw === null || raw === undefined) return null;
    let s = String(raw).trim().toLowerCase().replace(/,/g, "").replace(/\s+/g, "");
    if (!s) return allowZero ? 0 : null;
    s = s.replace(/gil$/i, "").replace(/g$/i, "").trim();
    if (!s) return null;
    let mult = 1;
    if (s.endsWith("k")) {
      mult = 1_000;
      s = s.slice(0, -1).trim();
    } else if (s.endsWith("m")) {
      mult = 1_000_000;
      s = s.slice(0, -1).trim();
    } else if (s.endsWith("b")) {
      mult = 1_000_000_000;
      s = s.slice(0, -1).trim();
    }
    if (!/^\d+(?:\.\d+)?$/.test(s)) return null;
    const val = Math.round(Number(s) * mult);
    if (!Number.isFinite(val) || val > 9_999_999_999) return null;
    if (!allowZero && val <= 0) return null;
    if (allowZero && val < 0) return null;
    return val;
  }

  function formatCountdown(returnUnix) {
    if (!returnUnix) return { text: t("subs.status.idle"), ready: false };
    const nowUnix = Math.floor(Date.now() / 1000) + state.clockOffsetSec;
    const rem = returnUnix - nowUnix;
    if (rem <= 0) return { text: t("subs.status.ready"), ready: true };
    const totalMins = Math.floor((rem + 59) / 60);
    const totalHours = Math.floor(totalMins / 60);
    const mins = totalMins % 60;
    const days = Math.floor(totalHours / 24);
    const hours = totalHours % 24;
    if (days > 0) return { text: t("subs.countdown.days", { d: days, h: hours }), ready: false };
    if (totalHours > 0) return { text: t("subs.countdown.hours", { h: totalHours, m: mins }), ready: false };
    return { text: t("subs.countdown.mins", { m: Math.max(1, totalMins) }), ready: false };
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

  function makeBtn(label, cls, onClick) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = cls;
    btn.textContent = label;
    btn.addEventListener("click", onClick);
    return btn;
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
    const fcHeaders = state.activeFcId > 0 ? { "X-FC-ID": String(state.activeFcId) } : {};
    const res = await fetch(path, {
      credentials: "same-origin",
      headers: {
        ...fcHeaders,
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

  function isWriter() {
    return Boolean(state.me?.authenticated && (state.me.role === "admin" || state.me.role === "officer"));
  }

  function isAdmin() {
    return Boolean(state.me?.authenticated && state.me.role === "admin");
  }

  function activeModules() {
    return state.overview?.modules || state.me?.modules || {
      member_banking: false,
      withdrawals: false,
      member_shares: false,
      submarines: true,
      submissions: true,
      watchlist: true,
      chest_audits: true,
      balance_chart: true,
      expense_chart: true,
      workshop_roi: false,
      member_direct_submit: true,
    };
  }

  function isOfficersOnlyRestricted() {
    const privacy = state.overview?.privacy_mode || state.me?.privacy_mode || "open";
    return privacy === "officers_only" && !isWriter();
  }

  function activePresetLabel(preset) {
    const map = {
      simple_treasury: "preset.simple.title",
      workshop_focus: "preset.workshop.title",
      coop_bank: "preset.coop.title",
      custom: "preset.custom.title",
    };
    return t(map[preset] || "preset.custom.title");
  }

  function setDrawerOpen(open, restoreFocus = false) {
    const sidebar = $("sidebar-nav");
    const main = $("main-workspace");
    const trigger = $("btn-mobile-nav");
    if (!sidebar) return;
    sidebar.classList.toggle("is-open", open);
    trigger?.setAttribute("aria-expanded", open ? "true" : "false");
    if (main) main.inert = open && window.matchMedia("(max-width: 860px)").matches;
    if (open) {
      $("btn-close-nav")?.focus();
    } else if (restoreFocus) {
      trigger?.focus();
    }
  }

  function switchTab(tablistId, panelPrefix, btnAttr, tabName, stateKey, focusBtn = false) {
    const list = $(tablistId);
    if (!list) return null;
    const tabs = Array.from(list.querySelectorAll(`[${btnAttr}]`));
    let target = tabs.find((b) => b.getAttribute(btnAttr) === tabName && !b.hidden);
    if (!target) {
      target = tabs.find((b) => !b.hidden) || tabs[0];
    }
    if (!target) return null;
    const chosen = target.getAttribute(btnAttr);
    state[stateKey] = chosen;
    tabs.forEach((btn) => {
      const active = btn.getAttribute(btnAttr) === chosen;
      btn.setAttribute("aria-selected", active ? "true" : "false");
      btn.setAttribute("tabindex", active ? "0" : "-1");
      const panel = $(`${panelPrefix}${btn.getAttribute(btnAttr)}`);
      if (panel) panel.hidden = !active;
    });
    if (focusBtn) target.focus();
    return chosen;
  }

  function bindTablist(tablistId, panelPrefix, btnAttr, stateKey) {
    const list = $(tablistId);
    if (!list) return;
    list.addEventListener("click", (e) => {
      const btn = e.target.closest(`[${btnAttr}]`);
      if (!btn || btn.hidden) return;
      switchTab(tablistId, panelPrefix, btnAttr, btn.getAttribute(btnAttr), stateKey, false);
    });
    list.addEventListener("keydown", (e) => {
      const tabs = Array.from(list.querySelectorAll(`[${btnAttr}]`)).filter((b) => !b.hidden);
      if (tabs.length === 0) return;
      const curIdx = tabs.indexOf(document.activeElement);
      if (curIdx < 0) return;
      let nextIdx = -1;
      if (e.key === "ArrowRight") nextIdx = (curIdx + 1) % tabs.length;
      else if (e.key === "ArrowLeft") nextIdx = (curIdx - 1 + tabs.length) % tabs.length;
      else if (e.key === "Home") nextIdx = 0;
      else if (e.key === "End") nextIdx = tabs.length - 1;
      if (nextIdx >= 0) {
        e.preventDefault();
        switchTab(tablistId, panelPrefix, btnAttr, tabs[nextIdx].getAttribute(btnAttr), stateKey, true);
      }
    });
  }

  function applyVisibility() {
    const isAuth = Boolean(state.me?.authenticated);
    const writer = isWriter();
    const admin = isAdmin();
    const mods = activeModules();
    const restricted = isOfficersOnlyRestricted();

    document.querySelectorAll(".admin-only").forEach((el) => {
      el.hidden = !admin;
    });
    document.querySelectorAll(".writer-only").forEach((el) => {
      el.hidden = !writer;
    });
    document.querySelectorAll(".auth-only").forEach((el) => {
      el.hidden = !isAuth;
    });
    document.querySelectorAll(".member-submit-only").forEach((el) => {
      el.hidden = !(isAuth && !writer && mods.submissions && mods.member_direct_submit);
    });
    document.querySelectorAll(".subs-mod-only").forEach((el) => {
      el.hidden = !mods.submarines;
    });
    document.querySelectorAll(".submissions-mod-only").forEach((el) => {
      el.hidden = !mods.submissions;
    });
    document.querySelectorAll(".watchlist-mod-only").forEach((el) => {
      el.hidden = !mods.watchlist;
    });
    document.querySelectorAll(".workshop-nav-only").forEach((el) => {
      el.hidden = !(mods.submarines || mods.watchlist);
    });
    document.querySelectorAll(".banking-mod-only").forEach((el) => {
      el.hidden = !mods.member_banking;
    });
    document.querySelectorAll(".withdrawals-mod-only").forEach((el) => {
      el.hidden = !(mods.member_banking && mods.withdrawals);
    });
    document.querySelectorAll(".shares-mod-only").forEach((el) => {
      el.hidden = !(mods.member_banking && mods.member_shares);
    });
    document.querySelectorAll(".audits-mod-only").forEach((el) => {
      el.hidden = !mods.chest_audits;
    });
    document.querySelectorAll(".bal-chart-only").forEach((el) => {
      el.hidden = !mods.balance_chart;
    });
    document.querySelectorAll(".exp-chart-only").forEach((el) => {
      el.hidden = !mods.expense_chart;
    });
    document.querySelectorAll(".roi-mod-only").forEach((el) => {
      el.hidden = !mods.workshop_roi;
    });
    document.querySelectorAll(".treasury-nav-only").forEach((el) => {
      el.hidden = restricted;
    });
    document.querySelectorAll(".members-nav-only").forEach((el) => {
      el.hidden = restricted;
    });

    if (state.view === "settings" && !admin) state.view = "overview";
    if (state.view === "workshop" && !(mods.submarines || mods.watchlist)) state.view = "overview";
    if ((state.view === "treasury" || state.view === "members") && restricted) state.view = "overview";
    if (!mods.submissions && state.treasuryTab === "submissions") state.treasuryTab = "ledger";
    if (!mods.chest_audits && state.treasuryTab === "checks") state.treasuryTab = "ledger";
    switchTab("treasury-tablist", "t-panel-", "data-treasury-tab", state.treasuryTab, "treasuryTab");
    switchTab("settings-tablist", "s-panel-", "data-settings-tab", state.settingsTab, "settingsTab");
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
    $("discord-login-divider").hidden = !me.discord_oauth_enabled;
    const inviteParam = new URLSearchParams(window.location.search).get("invite") || "";
    $("discord-login-btn").href = inviteParam
      ? `/api/v1/auth/discord/login?invite=${encodeURIComponent(inviteParam.trim())}`
      : "/api/v1/auth/discord/login";
    if (me.setup_required) {
      $("login-form").hidden = true;
      $("register-form").hidden = true;
    } else {
      if (inviteParam && me.registration_enabled) {
        $("reg-invite").value = inviteParam.trim();
        setAuthTab("register");
      } else {
        setAuthTab("login");
      }
    }
    updateShellChrome();
  }

  function updateShellChrome() {
    const me = state.me;
    if (!me || !$("auth-screen").hidden) {
      document.title = t("meta.authTitle", { subtitle: t("auth.subtitle") });
      return;
    }
    const fcName = state.overview?.fc_name || me.fc_name || "CompanyLedger";
    const world = state.overview?.world || me.world || t("common.selfHosted");
    $("sidebar-fc-name").textContent = fcName;
    $("mobile-fc-name").textContent = fcName;
    $("sidebar-world").textContent = world;
    $("current-user-label").textContent = me.authenticated
      ? (me.character_name || me.user || t("common.adminDefault"))
      : t("common.guest");
    $("current-role-badge").textContent = me.authenticated ? tRole(me.role) : tRole("readonly");
    $("auth-action-btn").textContent = me.authenticated ? t("auth.signOut") : t("auth.signIn");
    switchView(state.view);
  }

  function switchView(name) {
    const mods = activeModules();
    if (!VIEWS.includes(name)) name = "overview";
    if (name === "settings" && !isAdmin()) name = "overview";
    if (name === "workshop" && !(mods.submarines || mods.watchlist)) name = "overview";
    state.view = name;
    document.querySelectorAll(".nav-item").forEach((btn) => {
      btn.classList.toggle("is-active", btn.dataset.view === name);
    });
    VIEWS.forEach((v) => {
      const sec = $(`view-${v}`);
      if (sec) sec.hidden = v !== name;
    });
    const titleText = t(`view.${name}.title`);
    $("page-title").textContent = titleText;
    $("page-subtitle").textContent = t(`view.${name}.sub`);
    const brand = state.overview?.fc_name || state.me?.fc_name || "CompanyLedger";
    document.title = t("meta.pageTitle", { page: titleText, brand });
    setDrawerOpen(false, false);
  }

  function updatePendingBadges() {
    const mods = activeModules();
    const pendingCount = mods.submissions
      ? (state.overview?.pending_submissions_count ??
         state.submissions.filter((s) => s.status === "pending").length)
      : 0;
    const navBadge = $("nav-pending-badge");
    const tabBadge = $("tab-subm-count");
    [navBadge, tabBadge].forEach((el) => {
      if (!el) return;
      el.textContent = String(pendingCount);
      el.hidden = pendingCount <= 0;
    });
  }

  function renderFCSwitcher() {
    const wrap = $("fc-switcher-wrap");
    const sel = $("fc-switcher");
    if (!wrap || !sel) return;
    const fcs = state.fcs || [];
    wrap.hidden = fcs.length <= 1;
    if (fcs.length === 0) return;
    sel.replaceChildren();
    fcs.forEach((fc) => {
      const opt = document.createElement("option");
      opt.value = String(fc.id);
      opt.textContent = fc.world ? `${fc.fc_name} (${fc.world})` : fc.fc_name;
      if (fc.id === state.activeFcId) opt.selected = true;
      sel.append(opt);
    });
  }

  function updateCategorySuggestions() {
    const dl = $("category-suggestions");
    if (!dl) return;
    const kind = $("tx-kind")?.value || "";
    const cats = (state.categories || []).filter((c) => !c.is_archived && (!kind || c.kind === kind));
    if (cats.length === 0) return;
    dl.replaceChildren();
    cats.forEach((c) => {
      const opt = document.createElement("option");
      opt.value = c.name;
      dl.append(opt);
    });
  }

  async function bootstrap() {
    i18n.init();
    setupFormAccessibility();
    initTheme();
    syncPasswordToggleLabels();
    document.title = t("meta.authTitle", { subtitle: t("auth.subtitle") });
    try {
      state.me = await api("/api/v1/auth/me");
      if (state.me?.active_fc_id > 0) {
        state.activeFcId = state.me.active_fc_id;
        localStorage.setItem("cl_fc_id", String(state.activeFcId));
      }
      state.fcs = state.me?.fcs || [];
      state.categories = state.me?.categories || [];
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
    renderFCSwitcher();
    applyVisibility();
    updateShellChrome();
    await refreshAll();
  }

  async function refreshAll() {
    try {
      const overview = await api("/api/v1/overview");
      state.overview = overview;
      const restricted = Boolean(overview.redacted);

      const [fcsResp, catsResp, fundsResp, subResp, resResp] = await Promise.all([
        api("/api/v1/fcs").catch(() => ({ items: state.fcs })),
        api("/api/v1/categories").catch(() => ({ items: [] })),
        api("/api/v1/funds").catch(() => ({ items: [] })),
        api("/api/v1/submarines").catch(() => null),
        api("/api/v1/resources").catch(() => ({ items: [] })),
      ]);
      state.fcs = fcsResp?.items || state.fcs || [];
      state.categories = catsResp?.items || [];
      state.funds = fundsResp?.items || [];
      state.submarines = subResp;
      state.resources = resResp?.items || [];
      syncClockOffset(subResp?.server_time_unix);

      if (!restricted) {
        const [txResp, memResp, auditResp, deltaResp] = await Promise.all([
          api("/api/v1/transactions?limit=500"),
          api("/api/v1/members"),
          api("/api/v1/audits?limit=50"),
          api("/api/v1/chest/deltas?limit=50"),
        ]);
        state.transactions = txResp.items || [];
        state.members = memResp;
        state.audits = auditResp.items || [];
        state.deltas = deltaResp.items || [];
      } else {
        state.transactions = [];
        state.members = { total: {}, members: [] };
        state.audits = [];
        state.deltas = [];
      }

      if (state.me?.authenticated) {
        const [mySum, submResp] = await Promise.all([
          api("/api/v1/me/summary"),
          api("/api/v1/submissions"),
        ]);
        state.mySummary = mySum;
        state.submissions = submResp.items || [];
      } else {
        state.mySummary = null;
        state.submissions = [];
      }

      if (isAdmin()) {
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

      renderFCSwitcher();
      applyVisibility();
      updateShellChrome();
      updateMemberSuggestions();
      updateCategorySuggestions();
      renderAll();
    } catch (err) {
      toast(err.message, "error");
    }
  }

  function updateMemberSuggestions() {
    const dl = $("member-suggestions");
    if (!dl || !state.members?.members) return;
    dl.replaceChildren();
    state.members.members.forEach((m) => {
      const opt = document.createElement("option");
      opt.value = m.name;
      dl.append(opt);
    });
  }

  function renderAll() {
    updatePendingBadges();
    renderOverview();
    renderLedger();
    renderAuditsAndDeltas();
    renderSubmissions();
    renderWorkshop();
    renderMembers();
    renderSettings();
  }

  function buildStatCell(label, value, note) {
    const cell = document.createElement("div");
    cell.className = "stat-cell";
    const lbl = document.createElement("span");
    lbl.className = "stat-label";
    lbl.textContent = label;
    const val = document.createElement("strong");
    val.className = "stat-value";
    val.textContent = value;
    const sub = document.createElement("span");
    sub.className = "stat-note";
    sub.textContent = note;
    cell.append(lbl, val, sub);
    return cell;
  }

  function renderOverview() {
    const ov = state.overview;
    if (!ov) return;
    const mods = activeModules();
    const redacted = Boolean(ov.redacted);

    $("privacy-redacted-banner").hidden = !redacted;
    $("overview-hero-band").hidden = redacted;
    $("overview-charts-row").hidden = redacted || (!mods.balance_chart && !mods.expense_chart);
    $("overview-recent-card").hidden = redacted;

    if (!redacted) {
      $("hero-chest-gil").textContent = fmtGil(ov.chest_balance_gil);
      const recon = $("hero-recon-badge");
      recon.textContent = ov.reconciliation_ok ? t("dash.recon.ok") : t("dash.recon.mismatch");
      recon.className = `badge ${ov.reconciliation_ok ? "badge-ok" : "badge-bad"}`;
      $("hero-last-entry").textContent = ov.last_transaction_date
        ? t("dash.kpi.lastEntry", { date: ov.last_transaction_date })
        : t("dash.kpi.noEntries");

      const strip = $("overview-stats");
      const depositLabel = mods.member_banking ? t("dash.kpi.memberDeposits") : t("dash.kpi.donations");
      const cells = [
        buildStatCell(t("dash.kpi.totalAssets"), fmtGil(ov.total_assets_gil), t("dash.kpi.totalAssetsNote")),
        buildStatCell(
          depositLabel,
          fmtGil(ov.member_deposits_gil),
          t("dash.kpi.contributingMembers", { count: ov.contributing_members })
        ),
        buildStatCell(
          t("dash.recon.netOp", { val: "" }).replace(/:\s*$/, ""),
          fmtSignedGil(ov.net_operating_gil),
          `${fmtGil(ov.operating_income_gil)} / -${fmtGil(ov.operating_expense_gil)}`
        ),
      ];
      if (mods.workshop_roi && mods.submarines) {
        cells.push(buildStatCell(
          t("subs.net"),
          fmtSignedGil(ov.sub_net_gil),
          t("subs.revenueNote", { count: state.submarines?.roi?.income_entries || 0 })
        ));
      }
      strip.replaceChildren(...cells);

      if (mods.balance_chart) {
        window.CompanyLedgerCharts.renderBalanceChart($("chart-balance"), ov.balance_history || []);
      }
      if (mods.expense_chart) {
        window.CompanyLedgerCharts.renderExpenseChart($("chart-expenses"), ov.expense_breakdown || []);
      }

      // Recent transactions
      const tbody = $("dashboard-recent-body");
      tbody.replaceChildren();
      state.transactions.slice(0, 8).forEach((tx) => {
        const tr = document.createElement("tr");
        const flowCell = td(
          fmtSignedGil(tx.chest_flow_gil),
          `num ${tx.chest_flow_gil >= 0 ? "text-pos" : "text-neg"}`
        );
        tr.append(
          td(tx.tx_date),
          td(tKind(tx.kind)),
          td(tCategory(tx.category)),
          td(tx.member_name || "-"),
          flowCell,
          td(fmtGil(tx.chest_balance_gil), "num"),
          td(tx.details || "-")
        );
        tbody.append(tr);
      });
    }

    // My Character rail card
    const myCard = $("my-character-card");
    const myBody = $("my-character-body");
    if (state.me?.authenticated && state.mySummary) {
      myCard.hidden = false;
      const ms = state.mySummary;
      $("my-char-name-badge").textContent = ms.character_name || "-";
      myBody.replaceChildren();
      if (ms.member) {
        const grid = document.createElement("div");
        grid.className = "stat-strip";
        const depLabel = mods.member_banking ? t("dash.myChar.deposits") : t("dash.kpi.donations");
        const depNote = mods.member_shares ? `${ms.member.share_percent.toFixed(1)}%` : `${ms.member.deposit_count || 0}x`;
        grid.append(buildStatCell(depLabel, fmtGil(ms.member.total_deposit_gil), depNote));
        if (mods.withdrawals && mods.member_banking) {
          grid.append(
            buildStatCell(t("tbl.withdrawn"), fmtGil(ms.member.total_withdrawn_gil || 0), `${ms.member.withdrawal_count || 0}x`)
          );
        }
        myBody.append(grid);
        if (mods.member_banking && mods.withdrawals && ms.member.total_deposit_gil > 0 && (isWriter() || (mods.submissions && mods.member_direct_submit))) {
          const actRow = document.createElement("div");
          actRow.className = "action-row";
          actRow.append(
            makeBtn(t("members.withdrawBtn"), "btn btn-secondary btn-sm", () => {
              openMemberWithdrawModal(ms.character_name, !isWriter());
            })
          );
          myBody.append(actRow);
        }
        if (mods.submissions && ms.pending_submissions > 0) {
          myBody.append(badge(`${t("dash.myChar.pending")}: ${ms.pending_submissions}`, "badge-warn"));
        }
      } else {
        const hint = document.createElement("p");
        hint.className = "muted text-sm";
        hint.textContent = t("dash.myChar.unlinked");
        myBody.append(hint);
      }
    } else {
      myCard.hidden = true;
    }

    // Dynamic Budget Funds cards
    const fundsCard = $("budget-funds-card");
    const fundsList = $("budget-funds-list");
    const funds = ov.budget_funds || [];
    if (funds.length > 0) {
      fundsCard.hidden = false;
      fundsList.replaceChildren();
      funds.forEach((f) => {
        const item = document.createElement("div");
        item.className = "fund-item";
        const head = document.createElement("div");
        head.className = "fund-head";
        const title = document.createElement("strong");
        title.className = "text-sm";
        title.textContent = f.name;
        const pctVal = Math.max(0, Math.min(100, f.progress_percent || 0));
        head.append(title, badge(f.target_gil > 0 ? `${pctVal.toFixed(1)}%` : fmtGil(f.current_gil), pctVal >= 100 ? "badge-ok" : "badge-info"));
        item.append(head);
        if (f.target_gil > 0) {
          const track = document.createElement("div");
          track.className = "meter-track";
          const fill = document.createElement("div");
          fill.className = `meter-fill${pctVal >= 100 ? " is-complete" : ""}`;
          fill.style.inlineSize = `${pctVal.toFixed(1)}%`;
          track.append(fill);
          item.append(track);
        }
        if (!redacted) {
          const note = document.createElement("p");
          note.className = "muted text-sm";
          note.textContent = f.target_gil > 0
            ? `${fmtGil(f.current_gil)} / ${fmtGil(f.target_gil)}`
            : fmtGil(f.current_gil);
          item.append(note);
        }
        fundsList.append(item);
      });
    } else {
      fundsCard.hidden = true;
    }

    // Savings Goal card (fallback when no custom budget funds configured)
    const goalCard = $("savings-goal-card");
    if (funds.length === 0 && ov.savings_goal_gil > 0 && !redacted) {
      goalCard.hidden = false;
      $("goal-card-title").textContent = ov.savings_goal_name || t("dash.goal.title");
      const rawPct = (ov.chest_balance_gil / ov.savings_goal_gil) * 100;
      const pct = Math.max(0, Math.min(100, rawPct));
      $("goal-pct-badge").textContent = `${pct.toFixed(1)}%`;
      $("goal-pct-badge").className = `badge ${pct >= 100 ? "badge-ok" : "badge-info"}`;
      const fill = $("goal-meter-fill");
      fill.style.inlineSize = `${pct.toFixed(1)}%`;
      fill.classList.toggle("is-complete", pct >= 100);
      const remaining = Math.max(0, ov.savings_goal_gil - ov.chest_balance_gil);
      $("goal-progress-text").textContent =
        remaining === 0
          ? t("dash.goal.reached", {
              current: formatNumber(ov.chest_balance_gil),
              target: formatNumber(ov.savings_goal_gil),
            })
          : t("dash.goal.progress", {
              current: formatNumber(ov.chest_balance_gil),
              target: formatNumber(ov.savings_goal_gil),
              remaining: fmtGil(remaining),
            });
    } else {
      goalCard.hidden = true;
    }

    // Workshop Glance rail card
    const subBox = $("dashboard-subs-box");
    subBox.replaceChildren();
    const subs = state.submarines;
    if (subs && (subs.fleet?.length || subs.stock)) {
      const fleetCount = subs.fleet?.length || 0;
      const readyCount = (subs.fleet || []).filter(
        (s) => s.return_time_unix > 0 && formatCountdown(s.return_time_unix).ready
      ).length;
      const line1 = document.createElement("p");
      line1.textContent = t("dash.subs.line", {
        pct: subs.roi.roi_percent.toFixed(1),
        net: fmtSignedGil(subs.roi.net_profit_gil),
        count: fleetCount,
      });
      subBox.append(line1);
      if (readyCount > 0) {
        subBox.append(badge(`${readyCount} ${t("subs.status.ready")}`, "badge-ok"));
      }
      const line2 = document.createElement("p");
      line2.className = "muted text-sm";
      line2.textContent = subs.stock
        ? t("dash.subs.stockLine", {
            mrm: subs.stock.total_mrm,
            repairs: subs.stock.full_repairs_left,
            cer: subs.stock.total_ceruleum,
            status: tStatus(subs.stock.restock_status),
          })
        : t("dash.subs.stockAwait");
      subBox.append(line2);
    } else {
      const p = document.createElement("p");
      p.className = "muted text-sm";
      p.textContent = t("dash.subs.empty");
      subBox.append(p);
    }

    // Latest Chest Check rail card
    const auditBox = $("dashboard-audit-box");
    auditBox.replaceChildren();
    if (ov.latest_audit) {
      const a = ov.latest_audit;
      const b = badge(tStatus(a.status), a.status === "Matched" ? "badge-ok" : "badge-warn");
      const meta = document.createElement("p");
      meta.className = "muted text-sm";
      meta.textContent = t("dash.audit.by", { date: a.audit_date, actor: a.audited_by });
      const line = document.createElement("p");
      line.className = "text-sm";
      line.textContent = t("dash.audit.line", {
        actual: fmtGil(a.actual_gil),
        expected: fmtGil(a.expected_gil),
        variance: fmtSignedGil(a.variance_gil),
      });
      auditBox.append(b, meta, line);
    } else {
      const p = document.createElement("p");
      p.className = "muted text-sm";
      p.textContent = t("dash.audit.empty");
      auditBox.append(p);
    }
  }

  function renderLedger() {
    const q = ($("ledger-search").value || "").trim().toLowerCase();
    const kf = $("ledger-kind-filter").value;
    const sf = $("ledger-scope-filter").value;
    const rows = state.transactions.filter((tx) => {
      if (kf && tx.kind !== kf) return false;
      if (sf && tx.scope !== sf) return false;
      if (q) {
        const hay = `${tx.member_name} ${tx.category} ${tx.details} ${tx.tx_date}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });

    const tbody = $("ledger-body");
    tbody.replaceChildren();
    const writer = isWriter();

    rows.forEach((tx) => {
      const tr = document.createElement("tr");
      const kindTd = document.createElement("td");
      kindTd.append(badge(tKind(tx.kind), tx.kind === "withdrawal" ? "badge-warn" : ""));

      const flowTd = td(
        fmtSignedGil(tx.chest_flow_gil),
        `num ${tx.chest_flow_gil >= 0 ? "text-pos" : "text-neg"}`
      );
      const actTd = document.createElement("td");
      actTd.className = "writer-only";
      actTd.hidden = !writer;
      if (writer) {
        const row = document.createElement("div");
        row.className = "action-row";
        row.append(
          makeBtn(t("common.edit"), "btn btn-ghost btn-sm", () => openEditTxModal(tx)),
          makeBtn(t("common.delete"), "btn btn-danger btn-sm", async () => {
            try {
              await api(`/api/v1/transactions/${tx.id}`, { method: "DELETE" });
              toast(t("toast.txDeleted"));
              await refreshAll();
            } catch (err) {
              toast(err.message, "error");
            }
          })
        );
        actTd.append(row);
      }

      tr.append(
        td(tx.tx_date),
        kindTd,
        td(tCategory(tx.category)),
        td(tx.member_name || "-"),
        td(fmtGil(tx.amount_gil), "num"),
        flowTd,
        td(fmtGil(tx.chest_balance_gil), "num"),
        td(tSource(tx.source)),
        td(tx.details || "-"),
        actTd
      );
      tbody.append(tr);
    });

    $("ledger-count").textContent = t("ledger.countSummary", {
      shown: rows.length,
      total: state.transactions.length,
    });
  }

  function renderAuditsAndDeltas() {
    const writer = isWriter();
    const tbody = $("audits-body");
    tbody.replaceChildren();
    state.audits.forEach((a) => {
      const tr = document.createElement("tr");
      const stTd = document.createElement("td");
      stTd.append(badge(tStatus(a.status), a.status === "Matched" ? "badge-ok" : "badge-warn"));
      const actTd = document.createElement("td");
      actTd.className = "writer-only";
      actTd.hidden = !writer;
      if (writer && a.variance_gil !== 0) {
        actTd.append(
          makeBtn(t("common.fixVariance"), "btn btn-secondary btn-sm", () => openTxFromAuditVariance(a))
        );
      }
      tr.append(
        td(a.audit_date),
        td(a.audited_by),
        td(fmtGil(a.actual_gil), "num"),
        td(fmtGil(a.expected_gil), "num"),
        td(fmtSignedGil(a.variance_gil), `num ${a.variance_gil === 0 ? "" : "text-neg"}`),
        stTd,
        td(a.notes || "-"),
        actTd
      );
      tbody.append(tr);
    });

    const unlinked = state.deltas.filter((d) => !d.linked_transaction_id);
    const dbody = $("deltas-body");
    dbody.replaceChildren();
    $("deltas-tray").hidden = unlinked.length === 0;
    state.deltas.slice(0, 12).forEach((d) => {
      if (d.linked_transaction_id && unlinked.length === 0) return;
      const tr = document.createElement("tr");
      const actTd = document.createElement("td");
      if (d.linked_transaction_id) {
        actTd.append(badge(t("audits.linkedId", { id: d.linked_transaction_id }), "badge-ok"));
      } else if (writer) {
        actTd.append(makeBtn(t("audits.logTxBtn"), "btn btn-primary btn-sm", () => openTxFromDelta(d)));
      } else {
        actTd.append(badge(t("audits.unlinked"), "badge-warn"));
      }
      tr.append(
        td(fmtDateTime(d.observed_at)),
        td(fmtSignedGil(d.delta_gil), `num ${d.delta_gil >= 0 ? "text-pos" : "text-neg"}`),
        td(fmtGil(d.new_gil), "num"),
        td(d.observed_by),
        actTd
      );
      dbody.append(tr);
    });
  }

  function renderSubmissions() {
    const mods = activeModules();
    if (!mods.submissions) return;
    const filter = $("subm-status-filter")?.value || "all";
    const writer = isWriter();
    const rows = state.submissions.filter((s) => filter === "all" || s.status === filter);

    const tbody = $("submissions-body");
    tbody.replaceChildren();
    if (rows.length === 0) {
      const tr = document.createElement("tr");
      const cell = document.createElement("td");
      cell.colSpan = 8;
      cell.className = "muted";
      cell.textContent = t("subm.empty");
      tr.append(cell);
      tbody.append(tr);
      return;
    }

    rows.forEach((s) => {
      const tr = document.createElement("tr");
      const stVariant = s.status === "approved" ? "badge-ok" : s.status === "rejected" ? "badge-bad" : "badge-warn";
      const stTd = document.createElement("td");
      stTd.append(badge(tStatus(s.status), stVariant));
      if (s.review_note) {
        const noteSpan = document.createElement("span");
        noteSpan.className = "muted text-sm";
        noteSpan.textContent = ` ${s.review_note}`;
        stTd.append(noteSpan);
      }

      const actTd = document.createElement("td");
      const row = document.createElement("div");
      row.className = "action-row";
      if (s.status === "pending" && writer) {
        row.append(
          makeBtn(t("subm.approve"), "btn btn-primary btn-sm", async () => {
            try {
              await api(`/api/v1/submissions/${s.id}/approve`, { method: "POST", body: {} });
              toast(t("toast.submissionApproved"));
              await refreshAll();
            } catch (err) {
              toast(err.message, "error");
            }
          }),
          makeBtn(t("subm.reject"), "btn btn-danger btn-sm", async () => {
            const note = window.prompt(t("subm.rejectReasonPrompt"), "");
            if (note === null) return;
            try {
              await api(`/api/v1/submissions/${s.id}/reject`, {
                method: "POST",
                body: { review_note: note.trim() },
              });
              toast(t("toast.submissionRejected"));
              await refreshAll();
            } catch (err) {
              toast(err.message, "error");
            }
          })
        );
      }
      if (s.status === "pending" && (writer || (state.me?.user_id && s.submitted_by_user_id === state.me.user_id))) {
        row.append(
          makeBtn(t("subm.withdraw"), "btn btn-ghost btn-sm", async () => {
            try {
              await api(`/api/v1/submissions/${s.id}`, { method: "DELETE" });
              toast(t("toast.submissionDeleted"));
              await refreshAll();
            } catch (err) {
              toast(err.message, "error");
            }
          })
        );
      }
      actTd.append(row);

      tr.append(
        td(s.tx_date),
        td(s.submitted_by_name),
        td(tKind(s.kind)),
        td(tCategory(s.category || "-")),
        td(fmtGil(s.amount_gil), "num"),
        td(s.details || "-"),
        stTd,
        actTd
      );
      tbody.append(tr);
    });
  }

  async function adjustStockQuick(deltaMRM, deltaCer) {
    try {
      await api("/api/v1/stock", {
        method: "POST",
        body: {
          delta_mrm: deltaMRM,
          delta_ceruleum: deltaCer,
        },
      });
      toast(t("toast.stockUpdated"));
      await refreshAll();
    } catch (err) {
      toast(err.message, "error");
    }
  }

  async function adjustResourceQuick(resId, delta) {
    try {
      await api(`/api/v1/resources/${resId}`, {
        method: "PUT",
        body: { delta_quantity: delta },
      });
      toast(t("toast.resourceSaved"));
      await refreshAll();
    } catch (err) {
      toast(err.message, "error");
    }
  }

  function renderWorkshop() {
    const subs = state.submarines;
    const mods = activeModules();
    const writer = isWriter();

    if (mods.submarines && subs) {
      const roiGrid = $("subs-roi-grid");
      roiGrid.replaceChildren(
        buildStatCell(t("subs.capex"), fmtGil(subs.roi.capex_gil), t("subs.capexNote", { count: subs.roi.expense_entries })),
        buildStatCell(t("subs.revenue"), fmtGil(subs.roi.revenue_gil), t("subs.revenueNote", { count: subs.roi.income_entries })),
        buildStatCell(
          t("subs.net"),
          fmtSignedGil(subs.roi.net_profit_gil),
          subs.roi.net_profit_gil >= 0 ? t("subs.netEven") : t("subs.netProgress")
        ),
        buildStatCell(t("subs.roi"), `${subs.roi.roi_percent.toFixed(1)}%`, t("subs.roiNote"))
      );

      $("subs-tz-badge").textContent = t("subs.tzBadge", { tz: getBrowserTimeZone() });

      const fleet = $("subs-fleet-grid");
      fleet.replaceChildren();
      if (!subs.fleet || subs.fleet.length === 0) {
        const p = document.createElement("p");
        p.className = "muted text-sm";
        p.textContent = t("subs.fleetEmpty");
        fleet.append(p);
      } else {
        subs.fleet.forEach((s) => {
          const card = document.createElement("div");
          card.className = "sub-card";
          const head = document.createElement("div");
          head.className = "copy-row";
          const title = document.createElement("strong");
          title.textContent = t("subs.slotTitle", { slot: s.slot_index, name: s.name, rank: s.rank });
          const st = formatCountdown(s.return_time_unix);
          const timerBadge = badge(st.text, st.ready ? "badge-ok" : s.return_time_unix ? "badge-info" : "");
          if (s.return_time_unix) timerBadge.dataset.returnUnix = String(s.return_time_unix);
          head.append(title, timerBadge);

          const meta = document.createElement("p");
          meta.className = "text-sm";
          meta.textContent = t("subs.slotMeta", { build: s.build_code || "-", route: s.route_code || "-" });

          const timing = document.createElement("div");
          timing.className = "sub-meta-row";
          const retSpan = document.createElement("span");
          retSpan.textContent = t("subs.slotReturn", { time: fmtUnixDateTime(s.return_time_unix) });
          const syncSpan = document.createElement("span");
          syncSpan.textContent = t("subs.slotSynced", { time: fmtDateTime(s.updated_at) });
          timing.append(retSpan, syncSpan);

          const val = document.createElement("p");
          val.className = "muted text-sm";
          val.textContent = t("subs.slotSalvage", {
            sal: fmtGil(s.salvaged_accessories_gil),
            total: fmtGil(s.total_vendor_gil),
          });

          card.append(head, meta, timing, val);
          if (writer) {
            const actions = document.createElement("div");
            actions.className = "action-row";
            actions.append(
              makeBtn(t("workshop.logReturn"), "btn btn-primary btn-sm", () => openVoyageModal(s)),
              makeBtn(t("workshop.dispatchSub"), "btn btn-secondary btn-sm", () => openSubModal(s)),
              makeBtn(t("workshop.clearSlot"), "btn btn-ghost btn-sm", async () => {
                try {
                  await api(`/api/v1/submarines/${s.slot_index}`, { method: "DELETE" });
                  toast(t("toast.subDeleted"));
                  await refreshAll();
                } catch (err) {
                  toast(err.message, "error");
                }
              })
            );
            card.append(actions);
          }
          fleet.append(card);
        });
      }

      // Consumables & Credits box
      const stkBox = $("workshop-stock-box");
      stkBox.replaceChildren();
      if (subs.stock) {
        const s = subs.stock;
        const summary = document.createElement("p");
        summary.textContent = t("subs.stockPill", {
          mrm: `${s.total_mrm} (${s.chest_mrm}+${s.bag_mrm})`,
          repairs: s.full_repairs_left,
          cer: `${s.total_ceruleum} (${s.chest_ceruleum}+${s.bag_ceruleum})`,
          status: tStatus(s.restock_status),
        });
        const credits = document.createElement("p");
        credits.className = "muted text-sm";
        credits.textContent = t("workshop.fcCreditsVal", { val: formatNumber(s.fc_credits || 0) });
        stkBox.append(summary, credits);
      } else {
        const p = document.createElement("p");
        p.className = "muted text-sm";
        p.textContent = t("subs.stockAwaitLong");
        stkBox.append(p);
      }

      if (writer) {
        const quickRow = document.createElement("div");
        quickRow.className = "action-row";
        quickRow.append(
          makeBtn(`${t("workshop.quickMrm", { qty: "-20" })}`, "btn btn-secondary btn-sm", () => adjustStockQuick(-20, 0)),
          makeBtn(`${t("workshop.quickMrm", { qty: "+100" })}`, "btn btn-secondary btn-sm", () => adjustStockQuick(100, 0)),
          makeBtn(`${t("workshop.quickCer", { qty: "-20" })}`, "btn btn-secondary btn-sm", () => adjustStockQuick(0, -20)),
          makeBtn(`${t("workshop.quickCer", { qty: "+100" })}`, "btn btn-secondary btn-sm", () => adjustStockQuick(0, 100))
        );
        stkBox.append(quickRow);
      }

      // Voyages log
      const vbody = $("voyages-body");
      vbody.replaceChildren();
      (subs.recent_voyages || []).forEach((v) => {
        const tr = document.createElement("tr");
        const lootText = (v.loot || []).map((it) => `${it.name} x${it.quantity}`).join(", ") || "-";
        tr.append(
          td(fmtDateTime(v.completed_at)),
          td(v.submarine_name),
          td(v.route_code || "-"),
          td(fmtGil(v.salvaged_accessories_gil), "num"),
          td(fmtGil(v.total_vendor_gil), "num"),
          td(lootText)
        );
        vbody.append(tr);
      });
    }

    // Watchlist resources
    if (mods.watchlist) {
      const rbody = $("resources-body");
      rbody.replaceChildren();
      if (state.resources.length === 0) {
        const tr = document.createElement("tr");
        const cell = document.createElement("td");
        cell.colSpan = writer ? 7 : 6;
        cell.className = "muted";
        cell.textContent = t("watchlist.empty");
        tr.append(cell);
        rbody.append(tr);
      } else {
        state.resources.forEach((r) => {
          const tr = document.createElement("tr");
          const qtyTd = document.createElement("td");
          qtyTd.className = "num";
          const qtyTxt = document.createElement("span");
          const targetPart = r.target_quantity > 0 ? ` / ${r.target_quantity}` : "";
          qtyTxt.textContent = `${r.quantity}${targetPart} ${r.unit || ""} `;
          qtyTd.append(qtyTxt);
          if (r.target_quantity > 0) {
            const isLow = r.quantity < r.target_quantity;
            qtyTd.append(badge(t(isLow ? "watchlist.lowBadge" : "watchlist.okBadge"), isLow ? "badge-warn" : "badge-ok"));
          }

          const actTd = document.createElement("td");
          actTd.className = "writer-only";
          actTd.hidden = !writer;
          if (writer) {
            const row = document.createElement("div");
            row.className = "action-row";
            row.append(
              makeBtn("-1", "btn btn-secondary btn-sm", () => adjustResourceQuick(r.id, -1)),
              makeBtn("+1", "btn btn-secondary btn-sm", () => adjustResourceQuick(r.id, 1)),
              makeBtn(t("common.edit"), "btn btn-ghost btn-sm", () => openResourceModal(r)),
              makeBtn(t("common.delete"), "btn btn-danger btn-sm", async () => {
                try {
                  await api(`/api/v1/resources/${r.id}`, { method: "DELETE" });
                  toast(t("toast.resourceDeleted"));
                  await refreshAll();
                } catch (err) {
                  toast(err.message, "error");
                }
              })
            );
            actTd.append(row);
          }

          tr.append(
            td(r.name),
            td(r.category || "-"),
            qtyTd,
            td(r.chest_tab || "-"),
            td(r.notes || "-"),
            td(fmtDateTime(r.updated_at)),
            actTd
          );
          rbody.append(tr);
        });
      }
    }
  }

  function renderMembers() {
    if (!state.members) return;
    const writer = isWriter();
    const mods = activeModules();
    const showWithdrawals = Boolean(mods.member_banking && mods.withdrawals);
    const showShares = Boolean(mods.member_banking && mods.member_shares);
    const depCol = $("members-col-deposit");
    if (depCol) depCol.textContent = mods.member_banking ? t("tbl.totalDeposit") : t("dash.kpi.donations");

    const tbody = $("members-body");
    tbody.replaceChildren();
    state.members.members.forEach((m) => {
      const tr = document.createElement("tr");
      const wdTd = td(fmtGil(m.total_withdrawn_gil || 0), "num withdrawals-mod-only");
      wdTd.hidden = !showWithdrawals;

      const shareTd = document.createElement("td");
      shareTd.className = "shares-mod-only";
      shareTd.hidden = !showShares;
      const wrap = document.createElement("div");
      wrap.className = "share-bar-wrap";
      const bar = document.createElement("div");
      bar.className = "share-bar";
      const fill = document.createElement("div");
      fill.className = "share-bar-fill";
      fill.style.inlineSize = `${Math.min(100, Math.max(0, m.share_percent)).toFixed(1)}%`;
      bar.append(fill);
      const pct = document.createElement("span");
      pct.className = "text-sm";
      pct.textContent = `${m.share_percent.toFixed(1)}%`;
      wrap.append(bar, pct);
      shareTd.append(wrap);

      const actTd = document.createElement("td");
      actTd.className = "writer-only";
      actTd.hidden = !writer;
      if (writer) {
        const row = document.createElement("div");
        row.className = "action-row";
        row.append(makeBtn(t("common.edit"), "btn btn-ghost btn-sm", () => openMemberModal(m)));
        if (showWithdrawals && m.total_deposit_gil > 0) {
          row.append(makeBtn(t("members.withdrawBtn"), "btn btn-secondary btn-sm", () => openMemberWithdrawModal(m.name, false)));
        }
        if (m.id > 0) {
          row.append(
            makeBtn(t("common.remove"), "btn btn-danger btn-sm", async () => {
              try {
                await api(`/api/v1/members/${m.id}`, { method: "DELETE" });
                toast(t("toast.memberDeleted"));
                await refreshAll();
              } catch (err) {
                toast(err.message, "error");
              }
            })
          );
        }
        actTd.append(row);
      }

      tr.append(
        td(m.name),
        td(fmtGil(m.total_deposit_gil), "num"),
        wdTd,
        shareTd,
        actTd
      );
      tbody.append(tr);
    });
  }

  function openUserEditDialog(u) {
    $("edit-user-id").value = String(u.id);
    $("edit-user-username").value = u.username;
    $("edit-user-character").value = u.character_name || "";
    $("edit-user-discord-id").value = u.discord_user_id || "";
    $("btn-edit-user-clear-discord").hidden = !(u.discord_user_id || "");
    $("edit-user-role").value = u.role || "member";
    $("edit-user-active").checked = Boolean(u.is_active);
    $("edit-user-password").value = "";
    $("edit-user-error").hidden = true;
    openDialog("user-edit-dialog");
  }

  function renderSettings() {
    if (!isAdmin() || !state.settings) return;
    const s = state.settings;
    $("set-preset-badge").textContent = activePresetLabel(s.preset);
    document.querySelectorAll("[data-apply-preset]").forEach((btn) => {
      btn.classList.toggle("is-active", btn.dataset.applyPreset === s.preset);
    });
    $("set-fc-name").value = s.fc_name || "";
    $("set-world").value = s.world || "";
    $("set-fc-game-id").value = s.fc_game_id || "";
    $("set-goal-name").value = s.savings_goal_name || "";
    $("set-goal-gil").value = s.savings_goal_gil > 0 ? String(s.savings_goal_gil) : "";
    $("set-low-mrm").value = String(s.low_mrm_threshold ?? 200);
    $("set-low-cer").value = String(s.low_ceruleum_threshold ?? 200);
    $("set-privacy-mode").value = s.privacy_mode || "open";
    $("set-delta-mode").value = s.delta_auto_audit_mode || "record_only";
    $("set-mod-banking").checked = Boolean(s.enable_member_banking);
    $("set-mod-withdrawals").checked = Boolean(s.enable_withdrawals);
    $("set-mod-shares").checked = Boolean(s.enable_member_shares);
    $("set-mod-subs").checked = Boolean(s.enable_submarines);
    $("set-mod-roi").checked = Boolean(s.show_workshop_roi);
    $("set-mod-subm").checked = Boolean(s.enable_submissions);
    $("set-mod-direct-submit").checked = Boolean(s.member_direct_submit);
    $("set-mod-watch").checked = Boolean(s.enable_watchlist);
    $("set-mod-audits").checked = Boolean(s.enable_chest_audits);
    $("set-mod-bal-chart").checked = Boolean(s.enable_balance_chart);
    $("set-mod-exp-chart").checked = Boolean(s.enable_expense_chart);
    $("set-auto-voyage-income").checked = Boolean(s.auto_log_voyage_income);
    $("set-public-readonly").checked = Boolean(s.public_readonly);

    // Categories manager
    const catsList = $("categories-list");
    catsList.replaceChildren();
    (state.categories || []).forEach((c) => {
      const row = document.createElement("div");
      row.className = "manager-row";
      const info = document.createElement("div");
      info.className = "action-row";
      info.append(badge(tKind(c.kind), c.kind === "income" ? "badge-ok" : "badge-warn"));
      const lbl = document.createElement("span");
      lbl.textContent = c.name;
      info.append(lbl);
      if (c.is_workshop_metric) info.append(badge(t("cats.workshopTag"), "badge-info"));
      const actions = document.createElement("div");
      actions.className = "action-row";
      actions.append(
        makeBtn(t("common.delete"), "btn btn-danger btn-sm", async () => {
          try {
            await api(`/api/v1/categories/${c.id}`, { method: "DELETE" });
            toast(t("toast.categoryDeleted"));
            await refreshAll();
          } catch (err) {
            toast(err.message, "error");
          }
        })
      );
      row.append(info, actions);
      catsList.append(row);
    });

    // Budget funds manager
    const fundsList = $("funds-list");
    fundsList.replaceChildren();
    (state.funds || []).forEach((f) => {
      const row = document.createElement("div");
      row.className = "manager-row";
      const info = document.createElement("div");
      info.className = "action-row";
      const nm = document.createElement("strong");
      nm.textContent = f.name;
      info.append(nm, badge(f.target_gil > 0 ? fmtGil(f.target_gil) : f.mode, "badge-info"));
      if (f.category_filter) info.append(badge(f.category_filter));
      const actions = document.createElement("div");
      actions.className = "action-row";
      actions.append(
        makeBtn(t("common.delete"), "btn btn-danger btn-sm", async () => {
          try {
            await api(`/api/v1/funds/${f.id}`, { method: "DELETE" });
            toast(t("toast.fundDeleted"));
            await refreshAll();
          } catch (err) {
            toast(err.message, "error");
          }
        })
      );
      row.append(info, actions);
      fundsList.append(row);
    });

    // FC Workspaces manager
    const fcsList = $("fcs-list");
    fcsList.replaceChildren();
    (state.fcs || []).forEach((fc) => {
      const row = document.createElement("div");
      row.className = "manager-row";
      const info = document.createElement("div");
      info.className = "action-row";
      const nm = document.createElement("strong");
      nm.textContent = fc.world ? `${fc.fc_name} (${fc.world})` : fc.fc_name;
      info.append(nm, badge(activePresetLabel(fc.preset), fc.id === state.activeFcId ? "badge-ok" : ""));
      if (fc.fc_game_id) info.append(badge(fc.fc_game_id));
      const actions = document.createElement("div");
      actions.className = "action-row";
      if (fc.id !== state.activeFcId) {
        actions.append(
          makeBtn(t("fc.switchBtn"), "btn btn-secondary btn-sm", async () => {
            state.activeFcId = fc.id;
            localStorage.setItem("cl_fc_id", String(fc.id));
            await refreshAll();
          })
        );
      }
      if ((state.fcs || []).length > 1) {
        actions.append(
          makeBtn(t("common.delete"), "btn btn-danger btn-sm", async () => {
            try {
              await api(`/api/v1/fcs/${fc.id}`, { method: "DELETE" });
              if (state.activeFcId === fc.id) {
                state.activeFcId = 0;
                localStorage.removeItem("cl_fc_id");
              }
              toast(t("toast.fcDeleted"));
              await refreshAll();
            } catch (err) {
              toast(err.message, "error");
            }
          })
        );
      }
      row.append(info, actions);
      fcsList.append(row);
    });

    const kbody = $("apikeys-body");
    kbody.replaceChildren();
    state.apiKeys.forEach((k) => {
      const tr = document.createElement("tr");
      const st = document.createElement("td");
      st.append(badge(k.revoked_at ? tStatus("Revoked") : tStatus("Active"), k.revoked_at ? "badge-bad" : "badge-ok"));
      const act = document.createElement("td");
      if (!k.revoked_at) {
        act.append(
          makeBtn(t("common.revoke"), "btn btn-danger btn-sm", async () => {
            try {
              await api(`/api/v1/api-keys/${k.id}`, { method: "DELETE" });
              toast(t("toast.keyRevoked"));
              await refreshAll();
            } catch (err) {
              toast(err.message, "error");
            }
          })
        );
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
      const trig = document.createElement("td");
      if (w.notify_on_audit) trig.append(badge(t("settings.whTriggerAudit"), "badge-info"), " ");
      if (w.notify_on_tx) trig.append(badge(t("settings.whTriggerTx"), "badge-info"), " ");
      if (w.notify_on_sub_return) trig.append(badge(t("nav.workshop"), "badge-info"), " ");
      if (w.notify_on_delta) trig.append(badge(t("settings.whTriggerDelta", { min: formatNumber(w.min_delta_gil) }), "badge-warn"));
      const act = document.createElement("td");
      act.append(
        makeBtn(t("common.remove"), "btn btn-danger btn-sm", async () => {
          try {
            await api(`/api/v1/webhooks/${w.id}`, { method: "DELETE" });
            toast(t("toast.webhookRemoved"));
            await refreshAll();
          } catch (err) {
            toast(err.message, "error");
          }
        })
      );
      tr.append(td(w.name), td(w.masked_url), trig, act);
      wbody.append(tr);
    });

    const invBadge = $("invite-status-badge");
    invBadge.textContent = t(state.inviteEnabled ? "settings.inviteEnabled" : "settings.inviteDisabled");
    invBadge.className = `badge ${state.inviteEnabled ? "badge-ok" : ""}`;
    $("invite-code-box").hidden = !state.inviteCode;
    $("invite-code-value").textContent = state.inviteCode || "";
    $("btn-disable-invite").hidden = !state.inviteEnabled;

    const ubody = $("users-body");
    ubody.replaceChildren();
    state.users.forEach((u) => {
      const tr = document.createElement("tr");
      const st = document.createElement("td");
      st.append(badge(u.is_active ? t("status.active") : t("status.disabled"), u.is_active ? "badge-ok" : "badge-bad"));
      const act = document.createElement("td");
      const row = document.createElement("div");
      row.className = "action-row";
      row.append(makeBtn(t("settings.userEdit"), "btn btn-secondary btn-sm", () => openUserEditDialog(u)));
      if (!state.me?.user_id || state.me.user_id !== u.id) {
        row.append(
          makeBtn(t("common.delete"), "btn btn-danger btn-sm", async () => {
            try {
              await api(`/api/v1/users/${u.id}`, { method: "DELETE" });
              toast(t("toast.userDeleted"));
              await refreshAll();
            } catch (err) {
              toast(err.message, "error");
            }
          })
        );
      }
      act.append(row);
      const discordDisplay = u.discord_username
        ? `@${u.discord_username}`
        : (u.discord_user_id || "-");
      tr.append(
        td(u.username),
        td(u.character_name || "-"),
        td(discordDisplay),
        td(tRole(u.role)),
        st,
        td(u.last_login_at ? fmtDateTime(u.last_login_at) : t("common.never")),
        act
      );
      ubody.append(tr);
    });
  }

  function getWithdrawableBalance(memberName, mode) {
    const key = (memberName || "").trim().toLowerCase();
    if (!key) return null;
    const list = state.members?.members || [];
    const match = list.find((m) => (m.name || "").trim().toLowerCase() === key);
    let avail = match ? Math.max(0, match.total_deposit_gil || 0) : 0;
    if (mode === "submit") {
      const pendingTotal = (state.submissions || [])
        .filter((s) => s.status === "pending" && s.kind === "withdrawal" && (s.member_name || "").trim().toLowerCase() === key)
        .reduce((sum, s) => sum + (s.amount_gil || 0), 0);
      avail = Math.max(0, avail - pendingTotal);
    }
    if (
      mode === "edit" &&
      txEditOriginal &&
      txEditOriginal.kind === "withdrawal" &&
      (txEditOriginal.member_name || "").trim().toLowerCase() === key
    ) {
      avail += txEditOriginal.amount_gil || 0;
    }
    return avail;
  }

  function updateWithdrawBalanceHint() {
    const hint = $("tx-withdraw-hint");
    const kind = $("tx-kind").value;
    const mode = $("tx-mode").value;
    const memberInput = $("tx-member");
    const submitBtn = $("tx-submit-btn");

    const lockOwnMember = mode === "submit" && !isWriter() && kind === "withdrawal";
    memberInput.readOnly = lockOwnMember;
    if (lockOwnMember) {
      memberInput.value = state.me?.character_name || state.me?.user || "";
    }

    if (kind !== "withdrawal") {
      hint.hidden = true;
      hint.textContent = "";
      hint.className = "muted text-sm";
      submitBtn.disabled = false;
      return;
    }

    const avail = getWithdrawableBalance(memberInput.value, mode);
    if (avail === null) {
      hint.hidden = true;
      hint.textContent = "";
      hint.className = "muted text-sm";
      submitBtn.disabled = false;
      return;
    }

    const parsed = parseGilShorthand($("tx-amount").value, { allowZero: false });
    if (avail <= 0) {
      hint.textContent = t("txDlg.noBalance");
      hint.className = "text-sm text-neg";
      hint.hidden = false;
      submitBtn.disabled = true;
    } else if (parsed && parsed > avail) {
      hint.textContent = t("txDlg.exceedsBalance", { val: fmtGil(avail) });
      hint.className = "text-sm text-neg";
      hint.hidden = false;
      submitBtn.disabled = true;
    } else {
      hint.textContent = t("txDlg.availableBalance", { val: fmtGil(avail) });
      hint.className = "muted text-sm";
      hint.hidden = false;
      submitBtn.disabled = false;
    }
  }

  function syncTxDialogFields() {
    const kind = $("tx-kind").value;
    const needsMember = kind === "deposit" || kind === "withdrawal";
    $("tx-member-field").hidden = !needsMember;
    $("tx-category-field").hidden = kind !== "income" && kind !== "expense";
    updateCategorySuggestions();
    updateWithdrawBalanceHint();
  }

  function updateTxAmountPreview() {
    const parsed = parseGilShorthand($("tx-amount").value, { allowZero: false });
    $("tx-amount-preview").textContent = parsed ? t("txDlg.previewGil", { val: fmtGil(parsed) }) : "";
    updateWithdrawBalanceHint();
  }

  function configureTxModal(mode, titleKey, submitKey) {
    $("tx-mode").value = mode;
    $("tx-dialog-title").textContent = t(titleKey);
    $("tx-submit-btn").textContent = t(submitKey);
    $("tx-form-error").hidden = true;
    $("tx-advanced-details").open = false;
    document.querySelectorAll("#tx-presets .chip-btn").forEach((b) => b.classList.remove("is-active"));
  }

  function openCreateTxModal() {
    txEditOriginal = null;
    $("tx-form").reset();
    $("tx-edit-id").value = "";
    $("tx-delta-id").value = "";
    $("tx-date").value = localTodayISO();
    configureTxModal("create", "txDlg.title", "txDlg.save");
    syncTxDialogFields();
    updateTxAmountPreview();
    openDialog("tx-dialog");
  }

  function openSubmitTxModal() {
    txEditOriginal = null;
    $("tx-form").reset();
    $("tx-edit-id").value = "";
    $("tx-delta-id").value = "";
    $("tx-date").value = localTodayISO();
    $("tx-kind").value = "deposit";
    $("tx-member").value = state.me?.character_name || state.me?.user || "";
    configureTxModal("submit", "txDlg.submitTitle", "txDlg.submitBtn");
    syncTxDialogFields();
    updateTxAmountPreview();
    openDialog("tx-dialog");
  }

  function openEditTxModal(tx) {
    txEditOriginal = tx;
    $("tx-form").reset();
    $("tx-edit-id").value = String(tx.id);
    $("tx-delta-id").value = "";
    configureTxModal("edit", "txDlg.editTitle", "common.save");
    $("tx-kind").value = tx.kind === "legacy_investment" ? "income" : tx.kind;
    $("tx-date").value = tx.tx_date || localTodayISO();
    $("tx-member").value = tx.member_name || "";
    $("tx-category").value = tx.category || "";
    $("tx-amount").value = String(tx.amount_gil);
    $("tx-details").value = tx.details || "";
    $("tx-scope").value = tx.scope || "";
    if (tx.scope === "pass_through") $("tx-advanced-details").open = true;
    syncTxDialogFields();
    updateTxAmountPreview();
    openDialog("tx-dialog");
  }

  function openTxFromDelta(delta) {
    openCreateTxModal();
    $("tx-delta-id").value = String(delta.id);
    $("tx-kind").value = delta.delta_gil >= 0 ? "income" : "expense";
    syncTxDialogFields();
    $("tx-category").value = delta.delta_gil >= 0 ? "Market Board / Crafting" : "Consumables Buying";
    const obsDate = delta.observed_at ? localTodayISO(new Date(delta.observed_at)) : "";
    $("tx-date").value = obsDate || localTodayISO();
    $("tx-amount").value = String(Math.abs(delta.delta_gil));
    $("tx-details").value = t("audits.deltaDetailsPrefix", { delta: fmtSignedGil(delta.delta_gil) });
    updateTxAmountPreview();
  }

  function openTxFromAuditVariance(audit) {
    openCreateTxModal();
    $("tx-kind").value = audit.variance_gil > 0 ? "income" : "expense";
    syncTxDialogFields();
    $("tx-category").value = "Others";
    $("tx-date").value = audit.audit_date || localTodayISO();
    $("tx-amount").value = String(Math.abs(audit.variance_gil));
    $("tx-details").value = t("auditDlg.reconcileDetails", { date: audit.audit_date });
    updateTxAmountPreview();
    toast(t("toast.auditReconcilePrefill"));
  }

  function openMemberWithdrawModal(memberName, asSubmission = false) {
    if (asSubmission) {
      openSubmitTxModal();
    } else {
      openCreateTxModal();
    }
    $("tx-kind").value = "withdrawal";
    $("tx-member").value = memberName || "";
    syncTxDialogFields();
    updateTxAmountPreview();
  }

  function applyTxPreset(presetKey) {
    document.querySelectorAll("#tx-presets .chip-btn").forEach((b) => {
      b.classList.toggle("is-active", b.dataset.preset === presetKey);
    });
    const map = {
      sub_salvage: { kind: "income", cat: "Submarine / Workshop", scope: "" },
      deposit: { kind: "deposit", cat: "", scope: "" },
      withdrawal: { kind: "withdrawal", cat: "", scope: "" },
      consumables: { kind: "expense", cat: "Consumables Buying", scope: "" },
      housing_bid: { kind: "expense", cat: "Housing", scope: "pass_through" },
      housing_refund: { kind: "income", cat: "Housing", scope: "pass_through" },
    };
    const cfg = map[presetKey];
    if (!cfg) return;
    $("tx-kind").value = cfg.kind;
    syncTxDialogFields();
    if (cfg.cat) $("tx-category").value = cfg.cat;
    $("tx-scope").value = cfg.scope;
    if (cfg.scope === "pass_through") $("tx-advanced-details").open = true;
  }

  function openAuditModal() {
    $("audit-form").reset();
    $("audit-date").value = localTodayISO();
    $("audit-by").value = state.me?.character_name || state.me?.user || t("common.adminDefault");
    $("audit-preview").textContent = "";
    $("audit-form-error").hidden = true;
    openDialog("audit-dialog");
  }

  function openSubModal(sub = null) {
    $("sub-form").reset();
    $("sub-form-error").hidden = true;
    document.querySelectorAll("[data-sub-hours]").forEach((b) => b.classList.remove("is-active"));
    if (sub) {
      $("sub-slot").value = String(sub.slot_index);
      $("sub-name").value = sub.name || "";
      $("sub-rank").value = String(sub.rank || 1);
      $("sub-build").value = sub.build_code || "";
      $("sub-route").value = sub.route_code || "";
      $("sub-notes").value = sub.notes || "";
      const remHrs = sub.return_time_unix
        ? Math.max(0, Math.round(((sub.return_time_unix - (Math.floor(Date.now() / 1000) + state.clockOffsetSec)) / 3600) * 2) / 2)
        : 0;
      $("sub-duration-hours").value = String(remHrs);
    } else {
      const used = new Set((state.submarines?.fleet || []).map((f) => f.slot_index));
      const free = [1, 2, 3, 4].find((n) => !used.has(n)) || 1;
      $("sub-slot").value = String(free);
      $("sub-rank").value = "1";
      $("sub-duration-hours").value = "0";
    }
    openDialog("sub-dialog");
  }

  function openVoyageModal(sub) {
    $("voyage-form").reset();
    $("voy-form-error").hidden = true;
    $("voy-slot").value = String(sub.slot_index);
    $("voy-route").value = sub.route_code || "";
    $("voy-log-income").checked = true;
    $("voy-next-hours").value = "0";
    openDialog("voyage-dialog");
  }

  function openStockModal() {
    $("stock-form").reset();
    $("stk-form-error").hidden = true;
    const s = state.submarines?.stock;
    $("stk-chest-mrm").value = String(s?.chest_mrm ?? 0);
    $("stk-bag-mrm").value = String(s?.bag_mrm ?? 0);
    $("stk-chest-cer").value = String(s?.chest_ceruleum ?? 0);
    $("stk-bag-cer").value = String(s?.bag_ceruleum ?? 0);
    $("stk-fc-credits").value = String(s?.fc_credits ?? 0);
    $("stk-expense").value = "";
    openDialog("stock-dialog");
  }

  function openResourceModal(res = null) {
    $("resource-form").reset();
    $("res-form-error").hidden = true;
    $("res-edit-id").value = res ? String(res.id) : "";
    if (res) {
      $("res-name").value = res.name || "";
      $("res-category").value = res.category || "General";
      $("res-qty").value = String(res.quantity ?? 0);
      $("res-target").value = String(res.target_quantity ?? 0);
      $("res-unit").value = res.unit || "pcs";
      $("res-tab").value = res.chest_tab || "";
      $("res-notes").value = res.notes || "";
    }
    openDialog("resource-dialog");
  }

  function openMemberModal(member = null) {
    $("member-form").reset();
    $("member-form-error").hidden = true;
    if (member) {
      $("mem-name").value = member.name || "";
      $("mem-discord").value = member.discord_user_id || "";
      $("mem-role").value = member.role || "member";
      $("mem-active").checked = member.is_active !== false;
    } else {
      $("mem-role").value = "member";
      $("mem-active").checked = true;
    }
    openDialog("member-dialog");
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

  // Global & Shell Listeners
  document.querySelectorAll("dialog").forEach((d) => {
    d.addEventListener("close", () => {
      d.returnValue = "";
    });
  });

  document.addEventListener("click", (e) => {
    const closeId = e.target.closest("[data-close-dialog]")?.dataset.closeDialog;
    if (closeId) closeDialog(closeId);
    const gotoView = e.target.closest("[data-goto-view]")?.dataset.gotoView;
    if (gotoView) switchView(gotoView);
    const gotoTreasury = e.target.closest("[data-goto-treasury]")?.dataset.gotoTreasury;
    if (gotoTreasury) {
      switchView("treasury");
      switchTab("treasury-tablist", "t-panel-", "data-treasury-tab", gotoTreasury, "treasuryTab");
    }
    const pwBtn = e.target.closest("[data-toggle-password]");
    if (pwBtn) {
      const input = $(pwBtn.dataset.togglePassword);
      if (input) {
        input.type = input.type === "password" ? "text" : "password";
        syncPasswordToggleLabels();
      }
    }
  });

  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && $("sidebar-nav")?.classList.contains("is-open")) {
      setDrawerOpen(false, true);
    }
  });

  $("btn-mobile-nav").addEventListener("click", () => {
    const open = !$("sidebar-nav").classList.contains("is-open");
    setDrawerOpen(open, !open);
  });
  $("btn-close-nav").addEventListener("click", () => setDrawerOpen(false, true));
  $("btn-mobile-refresh").addEventListener("click", refreshAll);
  $("btn-refresh").addEventListener("click", refreshAll);

  bindTablist("treasury-tablist", "t-panel-", "data-treasury-tab", "treasuryTab");
  bindTablist("settings-tablist", "s-panel-", "data-settings-tab", "settingsTab");

  i18n.onChange(() => {
    updateShellChrome();
    syncPasswordToggleLabels();
    renderAll();
  });

  document.querySelectorAll(".nav-item").forEach((btn) => {
    btn.addEventListener("click", () => switchView(btn.dataset.view));
  });

  // Auth Listeners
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
    const selectedPreset = document.querySelector('input[name="setup_preset"]:checked')?.value || "simple_treasury";
    try {
      await api("/api/v1/auth/setup", {
        method: "POST",
        body: {
          fc_name: $("setup-fc-name").value,
          world: $("setup-world").value,
          preset: selectedPreset,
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

  function renderProfileDiscordSection() {
    const me = state.me || {};
    const statusEl = $("prof-discord-status");
    const detailEl = $("prof-discord-detail");
    const genBtn = $("btn-gen-discord-code");
    const unlinkBtn = $("btn-unlink-discord");
    const linked = Boolean(me.discord_user_id);

    statusEl.textContent = t(linked ? "profileDlg.discordLinked" : "profileDlg.discordUnlinked");
    statusEl.className = `badge ${linked ? "badge-ok" : ""}`.trim();
    if (linked) {
      const label = me.discord_username ? `@${me.discord_username} (${me.discord_user_id})` : me.discord_user_id;
      detailEl.textContent = label;
    } else {
      detailEl.textContent = t("profileDlg.discordDesc");
    }
    genBtn.textContent = t(linked ? "profileDlg.discordRegenBtn" : "profileDlg.discordGenBtn");
    unlinkBtn.hidden = !linked;
  }

  $("btn-account").addEventListener("click", async () => {
    const me = state.me;
    if (!me?.authenticated) return;
    const isOAuthOnly = me.username !== "admin" && !(me.user_id > 0);
    $("profile-oauth-note").hidden = !isOAuthOnly;
    $("profile-local-forms").hidden = isOAuthOnly;
    $("profile-form-error").hidden = true;
    $("password-form-error").hidden = true;
    $("profile-discord-error").hidden = true;
    $("prof-discord-code-box").hidden = true;
    if (!isOAuthOnly) {
      const isBuiltinAdmin = me.username === "admin";
      $("prof-username").value = isBuiltinAdmin ? "admin" : (me.username || "");
      $("prof-username").disabled = isBuiltinAdmin;
      $("prof-admin-hint").hidden = !isBuiltinAdmin;
      $("prof-character").value = me.character_name || "";
      $("pw-current").value = "";
      $("pw-new").value = "";
      renderProfileDiscordSection();
    }
    openDialog("profile-dialog");
    if (!isOAuthOnly) {
      try {
        const fresh = await api("/api/v1/auth/me");
        if (fresh?.authenticated) {
          state.me = fresh;
          $("prof-character").value = fresh.character_name || "";
          renderProfileDiscordSection();
          updateShellChrome();
        }
      } catch {
        // Keep current cached session info if offline or transient error.
      }
    }
  });

  $("btn-gen-discord-code").addEventListener("click", async () => {
    $("profile-discord-error").hidden = true;
    try {
      const res = await api("/api/v1/auth/discord-link/code", { method: "POST", body: {} });
      const mins = Math.max(1, Math.round((res.expires_in_seconds || 600) / 60));
      $("prof-discord-code-hint").textContent = t("profileDlg.discordCodeHint", { minutes: mins });
      $("prof-discord-cmd").textContent = res.command || `/fc link ${res.code || ""}`;
      $("prof-discord-expiry").textContent = res.expires_at ? fmtDateTime(res.expires_at) : "";
      $("prof-discord-code-box").hidden = false;
      toast(t("toast.discordCodeCreated"));
    } catch (err) {
      $("profile-discord-error").textContent = err.message;
      $("profile-discord-error").hidden = false;
    }
  });

  $("btn-copy-discord-cmd").addEventListener("click", () => {
    copyText($("prof-discord-cmd").textContent || "", "toast.discordCmdCopied", "toast.discordCopyFail");
  });

  $("btn-unlink-discord").addEventListener("click", async () => {
    $("profile-discord-error").hidden = true;
    try {
      await api("/api/v1/auth/discord-link", { method: "DELETE" });
      state.me.discord_user_id = "";
      state.me.discord_username = "";
      $("prof-discord-code-box").hidden = true;
      renderProfileDiscordSection();
      toast(t("toast.discordUnlinked"));
      await refreshAll();
    } catch (err) {
      $("profile-discord-error").textContent = err.message;
      $("profile-discord-error").hidden = false;
    }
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

  // Transaction & Submission Triggers
  $("btn-quick-tx").addEventListener("click", openCreateTxModal);
  $("qa-add-tx").addEventListener("click", openCreateTxModal);
  $("btn-ledger-add").addEventListener("click", openCreateTxModal);
  $("btn-member-submit").addEventListener("click", openSubmitTxModal);
  $("btn-subm-new").addEventListener("click", openSubmitTxModal);

  $("tx-kind").addEventListener("change", syncTxDialogFields);
  $("tx-member").addEventListener("input", updateWithdrawBalanceHint);
  $("tx-amount").addEventListener("input", updateTxAmountPreview);
  $("tx-presets").addEventListener("click", (e) => {
    const btn = e.target.closest("[data-preset]");
    if (btn) applyTxPreset(btn.dataset.preset);
  });

  $("tx-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("tx-form-error").hidden = true;
    const amountGil = parseGilShorthand($("tx-amount").value, { allowZero: false });
    if (!amountGil) {
      $("tx-form-error").textContent = t("txDlg.amountInvalid");
      $("tx-form-error").hidden = false;
      return;
    }
    const mode = $("tx-mode").value;
    const deltaID = parseInt($("tx-delta-id").value, 10);
    const payload = {
      kind: $("tx-kind").value,
      scope: $("tx-scope").value,
      member_name: $("tx-member").value.trim(),
      category: $("tx-category").value.trim(),
      tx_date: $("tx-date").value,
      amount_gil: amountGil,
      details: $("tx-details").value.trim(),
      delta_id: Number.isFinite(deltaID) && deltaID > 0 ? deltaID : null,
    };

    if (payload.kind === "withdrawal") {
      const avail = getWithdrawableBalance(payload.member_name, mode);
      if (avail !== null && payload.amount_gil > avail) {
        $("tx-form-error").textContent = avail <= 0
          ? t("txDlg.noBalance")
          : t("txDlg.exceedsBalance", { val: fmtGil(avail) });
        $("tx-form-error").hidden = false;
        return;
      }
    }

    try {
      if (mode === "edit") {
        const id = parseInt($("tx-edit-id").value, 10);
        await api(`/api/v1/transactions/${id}`, { method: "PUT", body: payload });
        toast(t("toast.txUpdated"));
      } else if (mode === "submit") {
        await api("/api/v1/submissions", { method: "POST", body: payload });
        toast(t("toast.submissionSent"));
      } else {
        await api("/api/v1/transactions", { method: "POST", body: payload });
        toast(t("toast.txSaved"));
      }
      closeDialog("tx-dialog");
      await refreshAll();
    } catch (err) {
      $("tx-form-error").textContent = err.message;
      $("tx-form-error").hidden = false;
    }
  });

  // Audit Listeners
  $("btn-quick-audit").addEventListener("click", openAuditModal);
  $("qa-audit").addEventListener("click", openAuditModal);
  $("btn-audits-new").addEventListener("click", openAuditModal);
  $("audit-actual").addEventListener("input", () => {
    const val = parseGilShorthand($("audit-actual").value, { allowZero: true });
    if (val === null || !state.overview) {
      $("audit-preview").textContent = "";
      return;
    }
    const expected = state.overview.chest_balance_gil || 0;
    $("audit-preview").textContent = t("auditDlg.previewDiff", {
      expected: fmtGil(expected),
      variance: fmtSignedGil(val - expected),
    });
  });

  $("audit-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("audit-form-error").hidden = true;
    const actualGil = parseGilShorthand($("audit-actual").value, { allowZero: true });
    if (actualGil === null) {
      $("audit-form-error").textContent = t("auditDlg.actualError");
      $("audit-form-error").hidden = false;
      return;
    }
    try {
      const saved = await api("/api/v1/audits", {
        method: "POST",
        body: {
          actual_gil: actualGil,
          audited_by: $("audit-by").value.trim(),
          audit_date: $("audit-date").value,
          notes: $("audit-notes").value.trim(),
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

  // Workshop / Submarines / Stock / Watchlist Listeners
  $("qa-sub").addEventListener("click", () => openSubModal(null));
  $("btn-add-sub").addEventListener("click", () => openSubModal(null));
  $("qa-stock").addEventListener("click", openStockModal);
  $("btn-update-stock").addEventListener("click", openStockModal);
  $("btn-add-resource").addEventListener("click", () => openResourceModal(null));

  document.querySelectorAll("[data-sub-hours]").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll("[data-sub-hours]").forEach((b) => b.classList.remove("is-active"));
      btn.classList.add("is-active");
      $("sub-duration-hours").value = btn.dataset.subHours;
    });
  });

  $("sub-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("sub-form-error").hidden = true;
    const slot = parseInt($("sub-slot").value, 10);
    const hours = parseFloat($("sub-duration-hours").value || "0");
    const mins = Number.isFinite(hours) && hours > 0 ? Math.round(hours * 60) : 0;
    try {
      await api(`/api/v1/submarines/${slot}`, {
        method: "PUT",
        body: {
          name: $("sub-name").value.trim(),
          rank: parseInt($("sub-rank").value || "1", 10),
          build_code: $("sub-build").value.trim(),
          route_code: $("sub-route").value.trim(),
          duration_minutes: mins,
          notes: $("sub-notes").value.trim(),
        },
      });
      closeDialog("sub-dialog");
      toast(t("toast.subSaved"));
      await refreshAll();
    } catch (err) {
      $("sub-form-error").textContent = err.message;
      $("sub-form-error").hidden = false;
    }
  });

  $("voyage-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("voy-form-error").hidden = true;
    const slot = parseInt($("voy-slot").value, 10);
    const salvage = parseGilShorthand($("voy-salvage").value, { allowZero: true }) ?? 0;
    const nextHours = parseFloat($("voy-next-hours").value || "0");
    const nextMins = Number.isFinite(nextHours) && nextHours > 0 ? Math.round(nextHours * 60) : 0;
    try {
      await api(`/api/v1/submarines/${slot}/voyage`, {
        method: "POST",
        body: {
          route_code: $("voy-route").value.trim(),
          salvaged_accessories_gil: salvage,
          total_vendor_gil: salvage,
          loot_summary: $("voy-loot").value.trim(),
          log_income: $("voy-log-income").checked,
          next_duration_minutes: nextMins,
        },
      });
      closeDialog("voyage-dialog");
      toast(t("toast.voyageLogged"));
      await refreshAll();
    } catch (err) {
      $("voy-form-error").textContent = err.message;
      $("voy-form-error").hidden = false;
    }
  });

  $("stock-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("stk-form-error").hidden = true;
    const expenseGil = parseGilShorthand($("stk-expense").value, { allowZero: true });
    if (expenseGil === null) {
      $("stk-form-error").textContent = t("txDlg.amountInvalid");
      $("stk-form-error").hidden = false;
      return;
    }
    try {
      await api("/api/v1/stock", {
        method: "POST",
        body: {
          chest_mrm: parseInt($("stk-chest-mrm").value || "0", 10),
          bag_mrm: parseInt($("stk-bag-mrm").value || "0", 10),
          chest_ceruleum: parseInt($("stk-chest-cer").value || "0", 10),
          bag_ceruleum: parseInt($("stk-bag-cer").value || "0", 10),
          fc_credits: parseInt($("stk-fc-credits").value || "0", 10),
          expense_gil: expenseGil,
        },
      });
      closeDialog("stock-dialog");
      toast(t("toast.stockUpdated"));
      await refreshAll();
    } catch (err) {
      $("stk-form-error").textContent = err.message;
      $("stk-form-error").hidden = false;
    }
  });

  $("resource-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("res-form-error").hidden = true;
    const editID = parseInt($("res-edit-id").value, 10);
    const body = {
      name: $("res-name").value.trim(),
      category: $("res-category").value.trim() || "General",
      quantity: parseInt($("res-qty").value || "0", 10),
      target_quantity: parseInt($("res-target").value || "0", 10),
      unit: $("res-unit").value.trim() || "pcs",
      chest_tab: $("res-tab").value.trim(),
      notes: $("res-notes").value.trim(),
    };
    try {
      if (Number.isFinite(editID) && editID > 0) {
        await api(`/api/v1/resources/${editID}`, { method: "PUT", body });
      } else {
        await api("/api/v1/resources", { method: "POST", body });
      }
      closeDialog("resource-dialog");
      toast(t("toast.resourceSaved"));
      await refreshAll();
    } catch (err) {
      $("res-form-error").textContent = err.message;
      $("res-form-error").hidden = false;
    }
  });

  // Member Listeners
  $("btn-add-member").addEventListener("click", () => openMemberModal(null));

  $("member-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    $("member-form-error").hidden = true;
    try {
      await api("/api/v1/members", {
        method: "POST",
        body: {
          character_name: $("mem-name").value.trim(),
          discord_user_id: $("mem-discord").value.trim(),
          role: $("mem-role").value,
          is_active: $("mem-active").checked,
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

  // Import Listeners
  const openImportModal = () => {
    $("import-form").reset();
    $("import-form-error").hidden = true;
    openDialog("import-dialog");
  };
  $("btn-import-csv").addEventListener("click", openImportModal);
  $("btn-settings-import").addEventListener("click", openImportModal);

  $("import-file").addEventListener("change", async (e) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const text = await file.text();
    $("import-text").value = text;
    if (file.name.toLowerCase().endsWith(".json") || text.trim().startsWith("{")) {
      $("import-format").value = "json";
    } else {
      $("import-format").value = "csv";
    }
  });

  $("import-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    $("import-form-error").hidden = true;
    const raw = $("import-text").value;
    if (!raw.trim()) {
      $("import-form-error").textContent = t("importDlg.emptyError");
      $("import-form-error").hidden = false;
      return;
    }
    const format = raw.trim().startsWith("{") ? "json" : $("import-format").value;
    try {
      if (format === "json") {
        let parsed;
        try {
          parsed = JSON.parse(raw);
        } catch (err) {
          throw new Error(err.message);
        }
        const res = await api("/api/v1/import/local-json", { method: "POST", body: parsed });
        closeDialog("import-dialog");
        toast(t("toast.backupImported", {
          tx: res.transactions_imported || 0,
          audits: res.audits_imported || 0,
          voy: res.voyages_imported || 0,
        }));
      } else {
        const res = await api("/api/v1/import/csv", { method: "POST", body: { csv: raw } });
        closeDialog("import-dialog");
        toast(t("toast.csvImported", { imported: res.imported, skipped: res.skipped }));
      }
      await refreshAll();
    } catch (err) {
      $("import-form-error").textContent = err.message;
      $("import-form-error").hidden = false;
    }
  });

  // Filters
  $("ledger-search").addEventListener("input", renderLedger);
  $("ledger-kind-filter").addEventListener("change", renderLedger);
  $("ledger-scope-filter").addEventListener("change", renderLedger);
  $("subm-status-filter").addEventListener("change", renderSubmissions);

  $("fc-switcher").addEventListener("change", async (e) => {
    const nextId = parseInt(e.target.value || "0", 10);
    if (nextId > 0) {
      state.activeFcId = nextId;
      localStorage.setItem("cl_fc_id", String(nextId));
      await refreshAll();
    }
  });

  document.querySelectorAll("[data-apply-preset]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      try {
        await api("/api/v1/settings", {
          method: "PUT",
          body: { preset: btn.dataset.applyPreset, apply_preset: true },
        });
        toast(t("toast.settingsUpdated"));
        await refreshAll();
      } catch (err) {
        toast(err.message, "error");
      }
    });
  });

  // Settings Listeners
  $("settings-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    const goalGil = parseGilShorthand($("set-goal-gil").value, { allowZero: true }) ?? 0;
    try {
      await api("/api/v1/settings", {
        method: "PUT",
        body: {
          fc_name: $("set-fc-name").value.trim(),
          world: $("set-world").value.trim(),
          fc_game_id: $("set-fc-game-id").value.trim(),
          preset: "custom",
          savings_goal_name: $("set-goal-name").value.trim(),
          savings_goal_gil: goalGil,
          low_mrm_threshold: parseInt($("set-low-mrm").value || "0", 10),
          low_ceruleum_threshold: parseInt($("set-low-cer").value || "0", 10),
          privacy_mode: $("set-privacy-mode").value,
          delta_auto_audit_mode: $("set-delta-mode").value,
          enable_member_banking: $("set-mod-banking").checked,
          enable_withdrawals: $("set-mod-withdrawals").checked,
          enable_member_shares: $("set-mod-shares").checked,
          enable_submarines: $("set-mod-subs").checked,
          show_workshop_roi: $("set-mod-roi").checked,
          enable_submissions: $("set-mod-subm").checked,
          member_direct_submit: $("set-mod-direct-submit").checked,
          enable_watchlist: $("set-mod-watch").checked,
          enable_chest_audits: $("set-mod-audits").checked,
          enable_balance_chart: $("set-mod-bal-chart").checked,
          enable_expense_chart: $("set-mod-exp-chart").checked,
          auto_log_voyage_income: $("set-auto-voyage-income").checked,
          public_readonly: $("set-public-readonly").checked,
        },
      });
      toast(t("toast.settingsUpdated"));
      await refreshAll();
    } catch (err) {
      toast(err.message, "error");
    }
  });

  $("category-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    try {
      await api("/api/v1/categories", {
        method: "POST",
        body: {
          kind: $("cat-kind").value,
          name: $("cat-name").value.trim(),
          is_workshop_metric: $("cat-workshop").checked,
        },
      });
      $("cat-name").value = "";
      $("cat-workshop").checked = false;
      toast(t("toast.categorySaved"));
      await refreshAll();
    } catch (err) {
      toast(err.message, "error");
    }
  });

  $("fund-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    const targetGil = parseGilShorthand($("fund-target").value, { allowZero: true }) ?? 0;
    try {
      await api("/api/v1/funds", {
        method: "POST",
        body: {
          name: $("fund-name").value.trim(),
          target_gil: targetGil,
          mode: $("fund-mode").value,
          category_filter: $("fund-category").value.trim(),
        },
      });
      $("fund-form").reset();
      toast(t("toast.fundSaved"));
      await refreshAll();
    } catch (err) {
      toast(err.message, "error");
    }
  });

  $("fc-create-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    try {
      const created = await api("/api/v1/fcs", {
        method: "POST",
        body: {
          fc_name: $("fc-new-name").value.trim(),
          world: $("fc-new-world").value.trim(),
          fc_game_id: $("fc-new-game-id").value.trim(),
          preset: $("fc-new-preset").value,
        },
      });
      $("fc-create-form").reset();
      state.activeFcId = created.id;
      localStorage.setItem("cl_fc_id", String(created.id));
      toast(t("toast.fcCreated"));
      await refreshAll();
    } catch (err) {
      toast(err.message, "error");
    }
  });

  $("apikey-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!e.target.reportValidity()) return;
    const fcSel = $("apikey-fc-scope").value;
    const fcId = fcSel === "0" ? 0 : (state.activeFcId > 0 ? state.activeFcId : 1);
    try {
      const res = await api("/api/v1/api-keys", {
        method: "POST",
        body: { label: $("apikey-label").value.trim(), scope: $("apikey-scope").value, fc_id: fcId },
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

  $("btn-copy-invite-link").addEventListener("click", () => {
    const code = $("invite-code-value").textContent || state.inviteCode || "";
    const url = `${window.location.origin}/?invite=${encodeURIComponent(code)}`;
    copyText(url, "toast.inviteLinkCopied", "toast.inviteCopyFail");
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

  $("edit-user-discord-id").addEventListener("input", () => {
    $("btn-edit-user-clear-discord").hidden = !$("edit-user-discord-id").value.trim();
  });

  $("btn-edit-user-clear-discord").addEventListener("click", () => {
    $("edit-user-discord-id").value = "";
    $("btn-edit-user-clear-discord").hidden = true;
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
          discord_user_id: $("edit-user-discord-id").value.trim(),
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
          name: $("wh-name").value.trim(),
          url: $("wh-url").value.trim(),
          notify_on_audit: $("wh-audit").checked,
          notify_on_tx: $("wh-tx").checked,
          notify_on_sub_return: $("wh-subreturn").checked,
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
