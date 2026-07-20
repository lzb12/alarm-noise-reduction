(() => {
  const $ = (sel) => document.querySelector(sel);
  const $$ = (sel) => [...document.querySelectorAll(sel)];
  const TOKEN_KEY = "saa_token";

  let selectedDuration = "4h";
  let me = { user: null, permissions: [], group_ids: [], all_groups: true };
  let permCatalog = [];
  let allRoles = [];
  let groupCache = [];
  let editingUserId = null;
  let editingRoleId = null;
  let editingDsId = null;
  let editingRuleId = null;
  let editingGroupId = null;
  let dsCache = [];
  let ruleCache = [];
  let ruleFilterGroup = "";
  let ruleFilterStatus = "";
  let ruleFilterQ = "";
  let promImportRules = [];
  let channelScope = "global";
  let lastGlobalNotification = null;

  const hasPerm = (key) => (me.permissions || []).includes(key);

  const toast = (msg) => {
    const el = $("#toast");
    el.textContent = msg;
    el.hidden = false;
    clearTimeout(toast._t);
    toast._t = setTimeout(() => { el.hidden = true; }, 2600);
  };

  const goLogin = () => {
    localStorage.removeItem(TOKEN_KEY);
    location.replace("/login.html");
  };

  const token = () => localStorage.getItem(TOKEN_KEY) || "";

  async function api(path, opts = {}) {
    const headers = { "Content-Type": "application/json", ...(opts.headers || {}) };
    const t = token();
    if (t) headers.Authorization = `Bearer ${t}`;
    const res = await fetch(path, { ...opts, headers });
    const data = await res.json().catch(() => ({}));
    if (res.status === 401) {
      goLogin();
      throw new Error(data.error || "未登录");
    }
    if (!res.ok) throw new Error(data.error || res.statusText);
    return data;
  }

  const fmtTime = (v) => {
    if (!v) return "—";
    const d = new Date(v);
    if (Number.isNaN(d.getTime())) return "—";
    return d.toLocaleString("zh-CN", { hour12: false });
  };

  const toLocalInput = (d) => {
    const pad = (n) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
  };

  const fromLocalInput = (v) => (v ? new Date(v).toISOString() : null);

  const sevClass = (s) => {
    const x = (s || "").toLowerCase();
    if (x === "critical" || x === "error") return "sev-critical";
    if (x === "warning" || x === "warn") return "sev-warning";
    return "sev-info";
  };

  const statusClass = (s) => {
    if (s === "active") return "st-active";
    if (s === "scheduled") return "st-scheduled";
    return "st-muted";
  };

  const statusLabel = { active: "生效中", scheduled: "待生效", expired: "已过期" };
  const actionLabel = {
    notified: "已通知",
    muted: "已屏蔽",
    suppressed: "冷却抑制",
    recovered: "已恢复",
  };

  function esc(s) {
    return String(s ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
  }

  function applyPermissionUI() {
    $$("[data-perm]").forEach((el) => {
      const need = el.dataset.perm;
      const ok = hasPerm(need);
      if (el.classList.contains("tab")) {
        el.hidden = !ok;
      } else if (el.id === "metrics" || el.classList.contains("panel")) {
        el.hidden = !ok;
        if (!ok) el.classList.remove("active");
      } else {
        el.hidden = !ok;
      }
    });

    const visibleTabs = $$(".tab").filter((t) => !t.hidden);
    const activeVisible = visibleTabs.find((t) => t.classList.contains("active"));
    if (!activeVisible && visibleTabs.length) {
      visibleTabs[0].click();
    } else if (activeVisible) {
      $$(".panel").forEach((p) => {
        p.classList.toggle("active", p.id === `panel-${activeVisible.dataset.tab}` && !p.hidden);
      });
    }

    $("#currentUser").textContent = me.user?.display_name || me.user?.username || "—";
  }

  function updatePeriodHint() {
    const hint = $("#periodHint");
    const custom = $("#customRange");
    if (selectedDuration === "custom") {
      custom.hidden = false;
      const start = $("#fStartsAt").value;
      const end = $("#fExpiresAt").value;
      if (start && end) hint.textContent = `自定义时间段：${fmtTime(start)} → ${fmtTime(end)}`;
      else hint.textContent = "请选择开始与结束时间";
      return;
    }
    custom.hidden = true;
    if (!selectedDuration) {
      hint.textContent = "永久屏蔽，直到手动解除";
      return;
    }
    const map = { "1h": "1 小时", "4h": "4 小时", "12h": "12 小时", "24h": "1 天", "168h": "7 天" };
    hint.textContent = `将从现在起屏蔽 ${map[selectedDuration] || selectedDuration}`;
  }

  function openMuteDialog(prefill = {}) {
    $("#fAlertname").value = prefill.alertname || "";
    $("#fHostname").value = prefill.hostname || "";
    $("#fInstance").value = prefill.instance || "";
    $("#fReason").value = prefill.reason || "";
    selectedDuration = "4h";
    $$("#durationChips .chip").forEach((c) => c.classList.toggle("active", c.dataset.duration === "4h"));
    const now = new Date();
    $("#fStartsAt").value = toLocalInput(now);
    $("#fExpiresAt").value = toLocalInput(new Date(now.getTime() + 4 * 3600 * 1000));
    updatePeriodHint();
    $("#muteDialog").showModal();
  }

  function renderAlerts(alerts) {
    const tbody = $("#alertRows");
    const empty = $("#alertEmpty");
    tbody.innerHTML = "";
    if (!alerts.length) {
      empty.hidden = false;
      return;
    }
    empty.hidden = true;
    const canMute = hasPerm("page.mutes");
    for (const a of alerts) {
      const tr = document.createElement("tr");
      const host = a.hostname || a.instance || "—";
      tr.innerHTML = `
        <td data-label="级别"><span class="pill ${sevClass(a.severity)}">${esc(a.severity || "unknown")}</span></td>
        <td class="mono" data-label="告警名称">${esc(a.alertname || "—")}</td>
        <td data-label="主机 / 实例">
          <div>${esc(host)}</div>
          ${a.job ? `<div class="muted-text">${esc(a.job)}</div>` : ""}
        </td>
        <td class="desc" data-label="描述">${esc(a.description || a.value || "—")}</td>
        <td class="mono muted-text" data-label="开始时间">${fmtTime(a.starts_at)}</td>
        <td data-label="状态">${a.muted ? '<span class="pill st-muted">已屏蔽</span>' : '<span class="pill st-active">推送中</span>'}</td>
        <td class="actions">${canMute ? '<button class="btn ghost sm mute-btn" type="button">屏蔽</button>' : ""}</td>`;
      const btn = tr.querySelector(".mute-btn");
      if (btn) {
        btn.addEventListener("click", () => openMuteDialog({
          alertname: a.alertname, hostname: a.hostname, instance: a.instance, reason: "临时屏蔽",
        }));
      }
      tbody.appendChild(tr);
    }
  }

  function renderMutes(mutes) {
    const tbody = $("#muteRows");
    const empty = $("#muteEmpty");
    tbody.innerHTML = "";
    if (!mutes.length) {
      empty.hidden = false;
      return;
    }
    empty.hidden = true;
    for (const m of mutes) {
      const cond = [
        m.alertname && `alertname=${m.alertname}`,
        m.hostname && `hostname=${m.hostname}`,
        m.instance && `instance=${m.instance}`,
      ].filter(Boolean).join(" · ") || "（宽匹配）";
      const windowText = !m.expires_at
        ? `${fmtTime(m.starts_at || m.created_at)} → 永久`
        : `${fmtTime(m.starts_at || m.created_at)} → ${fmtTime(m.expires_at)}`;
      const tr = document.createElement("tr");
      tr.innerHTML = `
        <td data-label="状态"><span class="pill ${statusClass(m.status)}">${statusLabel[m.status] || m.status}</span></td>
        <td class="mono" data-label="匹配条件">${esc(cond)}</td>
        <td class="muted-text" data-label="时间段">${esc(windowText)}</td>
        <td data-label="原因">${esc(m.reason || "—")}</td>
        <td class="actions"><button class="btn danger sm" type="button">解除</button></td>`;
      tr.querySelector("button").addEventListener("click", async () => {
        if (!confirm("确认解除该屏蔽规则？")) return;
        try {
          await api(`/api/v1/mutes/${encodeURIComponent(m.id)}`, { method: "DELETE" });
          toast("已解除屏蔽");
          refresh();
        } catch (e) {
          toast(e.message);
        }
      });
      tbody.appendChild(tr);
    }
  }

  function renderHistory(events, total) {
    const list = $("#historyList");
    const empty = $("#historyEmpty");
    const meta = $("#historyMeta");
    if (meta) {
      meta.textContent = total != null ? `共 ${total} 条历史记录（数据库持久化）` : "";
    }
    list.innerHTML = "";
    if (!events.length) {
      empty.hidden = false;
      return;
    }
    empty.hidden = true;
    for (const ev of events) {
      const div = document.createElement("div");
      div.className = "event";
      const targets = (ev.targets || []).slice(0, 5).join(", ");
      div.innerHTML = `
        <div class="event-time">${fmtTime(ev.time)}</div>
        <div>
          <div class="event-title">${actionLabel[ev.action] || ev.action} · ${esc(ev.alertname || "—")}</div>
          <div class="event-meta">
            <span class="pill ${sevClass(ev.severity)}">${esc(ev.severity || "—")}</span>
            · 影响 ${ev.count || 0}
            ${targets ? ` · ${esc(targets)}` : ""}
            ${ev.detail ? ` · ${esc(ev.detail)}` : ""}
          </div>
        </div>`;
      list.appendChild(div);
    }
  }

  function roleName(id) {
    return allRoles.find((r) => r.id === id)?.name || id;
  }

  function permLabel(key) {
    return permCatalog.find((p) => p.key === key)?.label || key;
  }

  function renderDatasources(list) {
    const tbody = $("#dsRows");
    const empty = $("#dsEmpty");
    tbody.innerHTML = "";
    if (!list.length) {
      empty.hidden = false;
      return;
    }
    empty.hidden = true;
    for (const ds of list) {
      const tr = document.createElement("tr");
      const auth = ds.username ? `Basic · ${ds.username}` : "无";
      tr.innerHTML = `
        <td data-label="名称">
          <div>${esc(ds.name)}</div>
          <div class="muted-text mono">${esc(ds.id)}</div>
        </td>
        <td class="mono" data-label="URL">${esc(ds.url)}</td>
        <td class="muted-text" data-label="认证">${esc(auth)}</td>
        <td data-label="状态">${ds.enabled ? '<span class="pill st-active">启用</span>' : '<span class="pill st-muted">停用</span>'}</td>
        <td class="row-actions">
          <button class="btn ghost sm test-ds" type="button">测试</button>
          <button class="btn ghost sm edit-ds" type="button">编辑</button>
          <button class="btn danger sm del-ds" type="button">删除</button>
        </td>`;
      tr.querySelector(".test-ds").addEventListener("click", async () => {
        try {
          const r = await api(`/api/v1/datasources/${encodeURIComponent(ds.id)}/test`, { method: "POST" });
          toast(r.ok ? `${r.message} · 告警规则 ${r.alert_rules} · ${r.latency_ms}ms` : r.message);
        } catch (e) {
          toast(e.message);
        }
      });
      tr.querySelector(".edit-ds").addEventListener("click", () => openDsDialog(ds));
      tr.querySelector(".del-ds").addEventListener("click", async () => {
        if (!confirm(`确认删除数据源 ${ds.name}？`)) return;
        try {
          await api(`/api/v1/datasources/${encodeURIComponent(ds.id)}`, { method: "DELETE" });
          toast("数据源已删除");
          refreshDatasources();
        } catch (e) {
          toast(e.message);
        }
      });
      tbody.appendChild(tr);
    }
  }

  function openDsDialog(ds = null) {
    editingDsId = ds?.id || null;
    $("#dsDialogTitle").textContent = ds ? "编辑 Prometheus 数据源" : "添加 Prometheus 数据源";
    $("#dsName").value = ds?.name || "";
    $("#dsURL").value = ds?.url || "";
    $("#dsUsername").value = ds?.username || "";
    $("#dsPassword").value = "";
    $("#dsPassword").placeholder = ds ? "留空则不修改密码" : "可选";
    $("#dsEnabled").checked = ds ? !!ds.enabled : true;
    $("#dsTestHint").textContent = "可先点「测试连接」验证 /api/v1/status/buildinfo";
    $("#dsDialog").showModal();
  }

  function dsName(id) {
    return dsCache.find((d) => d.id === id)?.name || id || "—";
  }

  function parseKV(text) {
    const out = {};
    String(text || "").split("\n").forEach((line) => {
      const s = line.trim();
      if (!s || s.startsWith("#")) return;
      const i = s.indexOf("=");
      if (i <= 0) return;
      out[s.slice(0, i).trim()] = s.slice(i + 1).trim();
    });
    return out;
  }

  function labelsToText(m) {
    if (!m || typeof m !== "object") return "";
    return Object.entries(m).map(([k, v]) => `${k}=${v}`).join("\n");
  }

  function fillDatasourceSelect(sel, selected) {
    sel.innerHTML = "";
    const enabled = dsCache.filter((d) => d.enabled !== false);
    if (!enabled.length) {
      sel.innerHTML = `<option value="">请先添加数据源</option>`;
      return;
    }
    for (const d of enabled) {
      const opt = document.createElement("option");
      opt.value = d.id;
      opt.textContent = `${d.name} (${d.url})`;
      if (selected && selected === d.id) opt.selected = true;
      sel.appendChild(opt);
    }
  }

  function groupName(id) {
    const g = groupCache.find((x) => x.id === id);
    return g ? g.name : (id || "—");
  }

  function fillGroupSelect(sel, selected) {
    if (!sel) return;
    const cur = selected || sel.value || "group-default";
    sel.innerHTML = "";
    const list = groupCache.length ? groupCache : [{ id: "group-default", name: "默认分组" }];
    for (const g of list) {
      const opt = document.createElement("option");
      opt.value = g.id;
      opt.textContent = g.name;
      sel.appendChild(opt);
    }
    if ([...sel.options].some((o) => o.value === cur)) sel.value = cur;
    else if (sel.options.length) sel.selectedIndex = 0;
  }

  function channelSummary(ch) {
    if (!ch) return "回退全局";
    const names = [];
    if (ch.feishu?.enabled && ch.feishu?.active) names.push("飞书");
    else if (ch.feishu?.enabled) names.push("飞书(待配)");
    if (ch.dingtalk?.enabled && ch.dingtalk?.active) names.push("钉钉");
    else if (ch.dingtalk?.enabled) names.push("钉钉(待配)");
    if (ch.wechat?.enabled && ch.wechat?.active) names.push("企微");
    else if (ch.wechat?.enabled) names.push("企微(待配)");
    return names.length ? names.join(" · ") : "回退全局";
  }

  function renderGroups(list) {
    const tbody = $("#groupRows");
    const empty = $("#groupEmpty");
    if (!tbody) return;
    tbody.innerHTML = "";
    if (!list.length) {
      if (empty) empty.hidden = false;
      return;
    }
    if (empty) empty.hidden = true;
    for (const g of list) {
      const tr = document.createElement("tr");
      const isDefault = g.id === "group-default";
      tr.innerHTML = `
        <td data-label="名称">
          <div>${esc(g.name)}</div>
          <div class="muted-text mono">${esc(g.id)}</div>
        </td>
        <td class="muted-text" data-label="说明">${esc(g.description || "—")}</td>
        <td data-label="通知通道">${esc(channelSummary(g.channels))}</td>
        <td class="row-actions">
          <button class="btn ghost sm edit-group" type="button">编辑</button>
          ${isDefault ? "" : '<button class="btn danger sm del-group" type="button">删除</button>'}
        </td>`;
      tr.querySelector(".edit-group").addEventListener("click", () => openGroupDialog(g));
      const del = tr.querySelector(".del-group");
      if (del) {
        del.addEventListener("click", async () => {
          if (!confirm(`确认删除分组 ${g.name}？`)) return;
          try {
            await api(`/api/v1/groups/${encodeURIComponent(g.id)}`, { method: "DELETE" });
            toast("分组已删除");
            refreshGroups();
          } catch (e) { toast(e.message); }
        });
      }
      tbody.appendChild(tr);
    }
  }

  function openGroupDialog(group = null) {
    editingGroupId = group?.id || null;
    $("#groupDialogTitle").textContent = group ? "编辑业务分组" : "新建业务分组";
    $("#gName").value = group?.name || "";
    $("#gDescription").value = group?.description || "";
    $("#groupDialog").showModal();
  }

  async function refreshGroups() {
    if (!hasPerm("page.groups") && !hasPerm("page.rules") && !hasPerm("page.channels") && !hasPerm("page.users") && !hasPerm("page.roles")) {
      return;
    }
    try {
      const d = await api("/api/v1/groups");
      groupCache = d.groups || [];
      if (hasPerm("page.groups")) renderGroups(groupCache);
      fillChannelScopeOptions();
      fillRuleFilterGroup();
      if (hasPerm("page.rules") && ruleCache.length) applyRuleFilters();
    } catch (e) {
      toast(e.message);
    }
  }

  function fillChannelScopeOptions() {
    const sel = $("#channelScope");
    if (!sel) return;
    const cur = sel.value || "global";
    sel.innerHTML = '<option value="global">全局默认</option>';
    for (const g of groupCache) {
      const opt = document.createElement("option");
      opt.value = g.id;
      opt.textContent = `分组：${g.name}`;
      sel.appendChild(opt);
    }
    if ([...sel.options].some((o) => o.value === cur)) sel.value = cur;
    else sel.value = "global";
  }

  function fillChannelsOnly(ch) {
    $("#feishuEnabled").checked = !!ch?.feishu?.enabled;
    $("#feishuURL").value = ch?.feishu?.webhook_url || "";
    $("#dingtalkEnabled").checked = !!ch?.dingtalk?.enabled;
    $("#dingtalkURL").value = ch?.dingtalk?.webhook_url || "";
    $("#wechatEnabled").checked = !!ch?.wechat?.enabled;
    $("#wechatURL").value = ch?.wechat?.webhook_url || "";
    fillChannelStatus("#feishuStatus", ch?.feishu);
    fillChannelStatus("#dingtalkStatus", ch?.dingtalk);
    fillChannelStatus("#wechatStatus", ch?.wechat);
  }

  async function loadChannelScope() {
    const scope = $("#channelScope")?.value || "global";
    channelScope = scope;
    const globalBlock = $("#channelGlobalSettings");
    if (globalBlock) globalBlock.hidden = scope !== "global";
    if (scope === "global") {
      if (lastGlobalNotification) fillSettings(lastGlobalNotification);
      else {
        const n = await api("/api/v1/settings/notification");
        lastGlobalNotification = n;
        fillSettings(n);
      }
      return;
    }
    const d = await api(`/api/v1/groups/${encodeURIComponent(scope)}/channels`);
    fillChannelsOnly(d.channels);
    $("#settingsHint").textContent = `正在编辑分组「${groupName(scope)}」的通知通道；未启用时回退全局`;
  }

  function fillRuleFilterGroup() {
    const sel = $("#ruleFilterGroup");
    if (!sel) return;
    const cur = ruleFilterGroup || sel.value || "";
    sel.innerHTML = '<option value="">全部分组</option>';
    for (const g of groupCache) {
      const opt = document.createElement("option");
      opt.value = g.id;
      opt.textContent = g.name;
      sel.appendChild(opt);
    }
    if ([...sel.options].some((o) => o.value === cur)) sel.value = cur;
    else sel.value = "";
    ruleFilterGroup = sel.value;
  }

  function filteredRules() {
    const q = ruleFilterQ.trim().toLowerCase();
    return ruleCache.filter((r) => {
      const gid = r.group_id || "group-default";
      if (ruleFilterGroup && gid !== ruleFilterGroup) return false;
      if (ruleFilterStatus === "enabled" && !r.enabled) return false;
      if (ruleFilterStatus === "disabled" && r.enabled) return false;
      if (q) {
        const hay = `${r.name || ""} ${r.note || ""} ${r.prom_ql || ""} ${groupName(gid)}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }

  function selectedRuleIDs() {
    return $$("#ruleRows .rule-check:checked").map((el) => el.value);
  }

  function syncRuleSelectionUI() {
    const ids = selectedRuleIDs();
    const n = ids.length;
    const countEl = $("#ruleSelectedCount");
    if (countEl) countEl.textContent = `已选 ${n}`;
    ["#btnBatchEnable", "#btnBatchDisable", "#btnBatchDelete"].forEach((sel) => {
      const btn = $(sel);
      if (btn) btn.disabled = n === 0;
    });
    const all = $$("#ruleRows .rule-check");
    const allBox = $("#ruleSelectAll");
    if (allBox) {
      allBox.checked = all.length > 0 && all.every((c) => c.checked);
      allBox.indeterminate = n > 0 && n < all.length;
    }
    const hasGroup = !!ruleFilterGroup;
    const gDis = $("#btnGroupDisable");
    const gDel = $("#btnGroupDelete");
    if (gDis) gDis.disabled = !hasGroup;
    if (gDel) gDel.disabled = !hasGroup;
  }

  function updateRuleMeta(list) {
    const el = $("#ruleMeta");
    if (!el) return;
    const total = ruleCache.length;
    const shown = list.length;
    const enabled = list.filter((r) => r.enabled).length;
    const g = ruleFilterGroup ? groupName(ruleFilterGroup) : "全部";
    el.textContent = `分组「${g}」· 显示 ${shown}/${total} · 启用 ${enabled}`;
  }

  function evalStatePill(rule) {
    if (!rule.enabled) return '<span class="pill st-muted">停用</span>';
    const st = rule.eval_state || "ok";
    if (st === "firing") return `<span class="pill sev-critical">firing ${rule.firing_count || 0}</span>`;
    if (st === "pending") return '<span class="pill sev-warning">pending</span>';
    if (st === "error") return `<span class="pill st-muted" title="${esc(rule.last_error || "")}">error</span>`;
    return '<span class="pill st-active">ok</span>';
  }

  function renderRules(list) {
    const tbody = $("#ruleRows");
    const empty = $("#ruleEmpty");
    tbody.innerHTML = "";
    updateRuleMeta(list);
    if (!list.length) {
      empty.hidden = false;
      empty.textContent = ruleCache.length
        ? "当前筛选条件下没有规则"
        : "暂无告警规则，可新建或从 Prometheus 导入";
      syncRuleSelectionUI();
      return;
    }
    empty.hidden = true;
    for (const rule of list) {
      const tr = document.createElement("tr");
      const ql = rule.prom_ql || "";
      tr.innerHTML = `
        <td class="col-check" data-label="">
          <input type="checkbox" class="rule-check" value="${esc(rule.id)}" />
        </td>
        <td data-label="名称">
          <div class="rule-name">${esc(rule.name)}</div>
          <div class="muted-text">${esc(rule.note || rule.source || "")}</div>
        </td>
        <td data-label="分组"><span class="pill group-pill">${esc(groupName(rule.group_id))}</span></td>
        <td data-label="级别"><span class="pill ${sevClass(rule.severity)}">${esc(rule.severity || "warning")}</span></td>
        <td data-label="数据源">${esc(dsName(rule.datasource_id))}</td>
        <td class="mono rule-ql" data-label="PromQL" title="${esc(ql)}">${esc(ql.length > 72 ? ql.slice(0, 72) + "…" : ql)}</td>
        <td class="mono" data-label="持续">${esc(rule.for || "0s")}</td>
        <td data-label="状态">${evalStatePill(rule)}</td>
        <td class="row-actions">
          <button class="btn ghost sm toggle-rule" type="button">${rule.enabled ? "停用" : "启用"}</button>
          <button class="btn ghost sm edit-rule" type="button">编辑</button>
          <button class="btn danger sm del-rule" type="button">删除</button>
        </td>`;
      tr.querySelector(".rule-check").addEventListener("change", syncRuleSelectionUI);
      tr.querySelector(".toggle-rule").addEventListener("click", async () => {
        try {
          await api(`/api/v1/alert-rules/${encodeURIComponent(rule.id)}/enabled`, {
            method: "POST", body: JSON.stringify({ enabled: !rule.enabled }),
          });
          toast(rule.enabled ? "已停用" : "已启用");
          refreshRules();
        } catch (e) { toast(e.message); }
      });
      tr.querySelector(".edit-rule").addEventListener("click", () => openRuleDialog(rule));
      tr.querySelector(".del-rule").addEventListener("click", async () => {
        if (!confirm(`确认删除规则 ${rule.name}？`)) return;
        try {
          await api(`/api/v1/alert-rules/${encodeURIComponent(rule.id)}`, { method: "DELETE" });
          toast("规则已删除");
          refreshRules();
        } catch (e) { toast(e.message); }
      });
      tbody.appendChild(tr);
    }
    syncRuleSelectionUI();
  }

  function applyRuleFilters() {
    renderRules(filteredRules());
  }

  async function batchRules(action, ids, groupID) {
    const body = { action };
    if (ids && ids.length) body.ids = ids;
    if (groupID) body.group_id = groupID;
    return api("/api/v1/alert-rules/batch", { method: "POST", body: JSON.stringify(body) });
  }

  function openRuleDialog(rule = null) {
    editingRuleId = rule?.id || null;
    $("#ruleDialogTitle").textContent = rule ? "编辑告警规则" : "新建告警规则";
    fillDatasourceSelect($("#arDatasource"), rule?.datasource_id);
    fillGroupSelect($("#arGroup"), rule?.group_id || ruleFilterGroup || "group-default");
    $("#arName").value = rule?.name || "";
    $("#arSeverity").value = rule?.severity || "warning";
    $("#arFor").value = rule?.for || "0s";
    $("#arCooldown").value = rule?.cooldown || "";
    $("#arPromQL").value = rule?.prom_ql || "";
    $("#arNote").value = rule?.note || "";
    $("#arSummary").value = rule?.annotations?.summary || "";
    $("#arDesc").value = rule?.annotations?.description || "";
    $("#arLabels").value = labelsToText(rule?.labels);
    $("#arEnabled").checked = rule ? !!rule.enabled : true;
    $("#ruleDialog").showModal();
  }

  async function refreshRules() {
    if (!hasPerm("page.rules")) return;
    try {
      const d = await api("/api/v1/alert-rules");
      ruleCache = d.rules || [];
      fillRuleFilterGroup();
      applyRuleFilters();
    } catch (e) {
      toast(e.message);
    }
  }

  async function refreshDatasources() {
    if (!hasPerm("page.datasources") && !hasPerm("page.rules") && !hasPerm("page.query")) return;
    try {
      const d = await api("/api/v1/datasources");
      dsCache = d.datasources || [];
      if (hasPerm("page.datasources")) renderDatasources(dsCache);
      if (hasPerm("page.query")) fillDatasourceSelect($("#qDatasource"), $("#qDatasource")?.value);
    } catch (e) {
      toast(e.message);
    }
  }

  let lastQuerySeries = [];
  let chartResizeBound = false;
  let chartHoverBound = false;
  let chartPlot = null; // { parsed, sx, sy, pad, cssW, cssH, minX, maxX }

  const CHART_COLORS = [
    "#00f0c8", "#ff4d8d", "#38bdf8", "#ffd166", "#a78bfa",
    "#5dff9f", "#fb7185", "#22d3ee", "#f472b6", "#94a3b8",
  ];

  function syncQueryView() {
    const view = $("#qView")?.value || "chart";
    const chartWrap = $("#queryChartWrap");
    const tableWrap = $("#queryResultWrap");
    if (!chartWrap || !tableWrap) return;
    chartWrap.hidden = view !== "chart";
    tableWrap.hidden = view !== "table";
    const range = $("#qRange");
    if (range) range.disabled = view !== "chart";
  }

  function formatMetric(metric) {
    if (!metric || typeof metric !== "object") return "{}";
    const name = metric.__name__ || "";
    const parts = Object.entries(metric)
      .filter(([k]) => k !== "__name__")
      .map(([k, v]) => `${k}="${v}"`);
    if (!name && !parts.length) return "{}";
    return name ? `${name}{${parts.join(", ")}}` : `{${parts.join(", ")}}`;
  }

  function renderQuerySamples(samples) {
    const tbody = $("#queryRows");
    const empty = $("#queryEmpty");
    tbody.innerHTML = "";
    if (!samples.length) {
      empty.hidden = false;
      empty.textContent = "查询成功，当前无命中序列";
      return;
    }
    empty.hidden = true;
    for (const s of samples) {
      const tr = document.createElement("tr");
      const ts = s.ts ? new Date(s.ts * 1000).toLocaleString("zh-CN", { hour12: false }) : "—";
      tr.innerHTML = `
        <td class="mono" data-label="指标 / Labels">${esc(formatMetric(s.metric))}</td>
        <td class="mono" data-label="值">${esc(s.value ?? "—")}</td>
        <td class="muted-text" data-label="时间">${esc(ts)}</td>`;
      tbody.appendChild(tr);
    }
  }

  function seriesToTable(series) {
    return (series || []).map((s) => {
      const last = (s.values || [])[(s.values || []).length - 1];
      return {
        metric: s.metric,
        value: last?.value ?? "—",
        ts: last?.ts || 0,
      };
    });
  }

  function renderLegend(series) {
    const box = $("#queryLegend");
    if (!box) return;
    box.innerHTML = "";
    series.slice(0, 40).forEach((s, i) => {
      const item = document.createElement("div");
      item.className = "query-legend-item";
      item.innerHTML = `<i class="query-legend-swatch" style="background:${CHART_COLORS[i % CHART_COLORS.length]}"></i><span title="${esc(formatMetric(s.metric))}">${esc(formatMetric(s.metric))}</span>`;
      box.appendChild(item);
    });
    if (series.length > 40) {
      const more = document.createElement("div");
      more.className = "muted-text";
      more.textContent = `…另有 ${series.length - 40} 条未展示`;
      box.appendChild(more);
    }
  }

  function fmtNum(y) {
    if (!Number.isFinite(y)) return "—";
    if (Math.abs(y) >= 1000 || (Math.abs(y) > 0 && Math.abs(y) < 0.01)) return y.toExponential(3);
    return String(Number(y.toPrecision(6)));
  }

  function drawQueryChart(series, hoverX = null) {
    const canvas = $("#queryChart");
    const empty = $("#queryChartEmpty");
    const tip = $("#queryTooltip");
    if (!canvas) return;
    const ctx = canvas.getContext("2d");
    const dpr = window.devicePixelRatio || 1;
    const cssW = canvas.clientWidth || canvas.parentElement?.clientWidth || 800;
    const cssH = 320;
    canvas.width = Math.floor(cssW * dpr);
    canvas.height = Math.floor(cssH * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, cssW, cssH);

    const list = (series || []).slice(0, 20);
    if (!list.length || list.every((s) => !(s.values || []).length)) {
      chartPlot = null;
      if (tip) tip.hidden = true;
      if (empty) {
        empty.hidden = false;
        empty.textContent = "查询成功，当前无命中序列";
      }
      renderLegend([]);
      return;
    }
    if (empty) empty.hidden = true;

    let minX = Infinity, maxX = -Infinity, minY = Infinity, maxY = -Infinity;
    const parsed = list.map((s) => {
      const pts = (s.values || []).map((p) => {
        const x = Number(p.ts);
        const y = Number(p.value);
        if (Number.isFinite(x)) {
          minX = Math.min(minX, x);
          maxX = Math.max(maxX, x);
        }
        if (Number.isFinite(y)) {
          minY = Math.min(minY, y);
          maxY = Math.max(maxY, y);
        }
        return { x, y: Number.isFinite(y) ? y : null };
      }).filter((p) => Number.isFinite(p.x) && p.y != null);
      return { metric: s.metric, pts };
    });

    if (!Number.isFinite(minX) || !Number.isFinite(maxX)) {
      chartPlot = null;
      if (empty) { empty.hidden = false; empty.textContent = "无有效时间点"; }
      return;
    }
    if (!Number.isFinite(minY) || !Number.isFinite(maxY)) {
      minY = 0; maxY = 1;
    }
    if (minY === maxY) {
      minY -= 1;
      maxY += 1;
    }

    const pad = { l: 54, r: 16, t: 16, b: 34 };
    const plotW = cssW - pad.l - pad.r;
    const plotH = cssH - pad.t - pad.b;
    const xSpan = Math.max(maxX - minX, 1);
    const ySpan = Math.max(maxY - minY, 1e-9);
    const sx = (x) => pad.l + ((x - minX) / xSpan) * plotW;
    const sy = (y) => pad.t + (1 - (y - minY) / ySpan) * plotH;
    chartPlot = { parsed, sx, sy, pad, cssW, cssH, minX, maxX, plotW };

    ctx.strokeStyle = "rgba(0,240,200,0.12)";
    ctx.lineWidth = 1;
    ctx.fillStyle = "#8aa4c0";
    ctx.font = "11px IBM Plex Mono, monospace";
    for (let i = 0; i <= 4; i++) {
      const yv = minY + (ySpan * i) / 4;
      const y = sy(yv);
      ctx.beginPath();
      ctx.moveTo(pad.l, y);
      ctx.lineTo(pad.l + plotW, y);
      ctx.stroke();
      ctx.fillText(fmtNum(yv), 4, y + 3);
    }
    const ticks = 5;
    for (let i = 0; i <= ticks; i++) {
      const xv = minX + (xSpan * i) / ticks;
      const x = sx(xv);
      const d = new Date(xv * 1000);
      const label = `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
      ctx.fillText(label, x - 14, cssH - 10);
    }

    parsed.forEach((ser, idx) => {
      const color = CHART_COLORS[idx % CHART_COLORS.length];
      const pts = ser.pts;
      if (!pts.length) return;
      ctx.beginPath();
      pts.forEach((p, i) => {
        const x = sx(p.x);
        const y = sy(p.y);
        if (i === 0) ctx.moveTo(x, y);
        else ctx.lineTo(x, y);
      });
      ctx.strokeStyle = color;
      ctx.lineWidth = 2.2;
      ctx.lineJoin = "round";
      ctx.shadowColor = color;
      ctx.shadowBlur = 8;
      ctx.stroke();
      ctx.shadowBlur = 0;
    });

    if (hoverX != null && hoverX >= pad.l && hoverX <= pad.l + plotW) {
      const t = (hoverX - pad.l) / plotW;
      const targetTs = minX + t * xSpan;
      const lines = [];
      let nearestTs = targetTs;
      parsed.forEach((ser, idx) => {
        if (!ser.pts.length) return;
        let best = ser.pts[0];
        let bestDist = Math.abs(best.x - targetTs);
        for (const p of ser.pts) {
          const d = Math.abs(p.x - targetTs);
          if (d < bestDist) { best = p; bestDist = d; }
        }
        nearestTs = best.x;
        const color = CHART_COLORS[idx % CHART_COLORS.length];
        ctx.beginPath();
        ctx.fillStyle = color;
        ctx.arc(sx(best.x), sy(best.y), 4, 0, Math.PI * 2);
        ctx.fill();
        lines.push(`${formatMetric(ser.metric)}\n${fmtNum(best.y)}`);
      });
      ctx.strokeStyle = "rgba(0,240,200,0.55)";
      ctx.setLineDash([4, 4]);
      ctx.beginPath();
      ctx.moveTo(sx(nearestTs), pad.t);
      ctx.lineTo(sx(nearestTs), pad.t + plotH);
      ctx.stroke();
      ctx.setLineDash([]);
      if (tip) {
        const d = new Date(nearestTs * 1000);
        tip.hidden = false;
        tip.textContent = `${d.toLocaleString("zh-CN", { hour12: false })}\n\n` + lines.join("\n\n");
        const left = Math.min(Math.max(sx(nearestTs) + 12, 8), cssW - 180);
        tip.style.left = `${left}px`;
        tip.style.top = "20px";
      }
    } else if (tip) {
      tip.hidden = true;
    }

    renderLegend(list);
  }

  function redrawChart() {
    if (($("#qView")?.value || "chart") !== "chart") return;
    drawQueryChart(lastQuerySeries);
  }

  function bindChartHover() {
    if (chartHoverBound) return;
    const canvas = $("#queryChart");
    if (!canvas) return;
    chartHoverBound = true;
    canvas.addEventListener("mousemove", (e) => {
      if (!chartPlot || ($("#qView")?.value || "chart") !== "chart") return;
      const rect = canvas.getBoundingClientRect();
      const x = e.clientX - rect.left;
      drawQueryChart(lastQuerySeries, x);
    });
    canvas.addEventListener("mouseleave", () => {
      drawQueryChart(lastQuerySeries, null);
    });
  }

  async function runQuery() {
    const body = {
      datasource_id: $("#qDatasource").value,
      prom_ql: $("#qPromQL").value.trim(),
    };
    if (!body.datasource_id) {
      toast("请先选择数据源（或到「数据源」页添加）");
      return;
    }
    if (!body.prom_ql) {
      toast("请填写 PromQL");
      return;
    }
    const view = $("#qView")?.value || "chart";
    syncQueryView();
    $("#queryMeta").textContent = "查询中…";
    try {
      if (view === "chart") {
        body.mode = "range";
        body.range = $("#qRange")?.value || "1h";
        const r = await api("/api/v1/query", { method: "POST", body: JSON.stringify(body) });
        lastQuerySeries = r.series || [];
        const n = r.count || 0;
        $("#queryMeta").textContent = `折线图 · ${n} 条序列 · 范围 ${body.range} · step ${r.step || "—"} · ${new Date().toLocaleTimeString("zh-CN", { hour12: false })}`;
        bindChartHover();
        drawQueryChart(lastQuerySeries);
        renderQuerySamples(seriesToTable(lastQuerySeries));
        toast(n ? `查询成功，共 ${n} 条序列` : "查询成功，无命中");
      } else {
        body.mode = "instant";
        const r = await api("/api/v1/query", { method: "POST", body: JSON.stringify(body) });
        lastQuerySeries = [];
        chartPlot = null;
        const n = r.count || 0;
        $("#queryMeta").textContent = `表格 · 即时 ${n} 条 · ${new Date().toLocaleTimeString("zh-CN", { hour12: false })}`;
        renderQuerySamples(r.samples || []);
        const empty = $("#queryChartEmpty");
        if (empty) { empty.hidden = false; empty.textContent = "表格模式不渲染图表，可切换到「图表」"; }
        $("#queryLegend").innerHTML = "";
        const tip = $("#queryTooltip");
        if (tip) tip.hidden = true;
        toast(n ? `查询成功，共 ${n} 条` : "查询成功，无命中");
      }
    } catch (e) {
      $("#queryMeta").textContent = e.message;
      $("#queryRows").innerHTML = "";
      lastQuerySeries = [];
      chartPlot = null;
      const empty = $("#queryEmpty");
      empty.hidden = false;
      empty.textContent = "查询失败";
      const cempty = $("#queryChartEmpty");
      if (cempty) { cempty.hidden = false; cempty.textContent = "查询失败"; }
      $("#queryLegend").innerHTML = "";
      const tip = $("#queryTooltip");
      if (tip) tip.hidden = true;
      toast(e.message);
    }
  }

  function openImportDialog() {
    fillDatasourceSelect($("#importDatasource"));
    fillGroupSelect($("#importGroup"), ruleFilterGroup || "group-default");
    $("#importEnabled").checked = false;
    $("#importList").innerHTML = "";
    $("#importMeta").textContent = "选择数据源后点击「拉取规则」";
    promImportRules = [];
    $("#importDialog").showModal();
  }

  function renderImportList(rules) {
    const box = $("#importList");
    box.innerHTML = "";
    if (!rules.length) {
      box.innerHTML = `<div class="empty" style="padding:20px">该数据源暂无 alerting 规则</div>`;
      return;
    }
    for (const r of rules) {
      const row = document.createElement("label");
      row.className = "import-item";
      row.innerHTML = `
        <input type="checkbox" class="import-check" value="${esc(r.name)}" checked />
        <div>
          <div class="title">${esc(r.name)} <span class="muted-text">${esc(r.group || "")}</span></div>
          <div class="ql">${esc(r.query || "")}</div>
        </div>`;
      box.appendChild(row);
    }
    $("#importMeta").textContent = `共 ${rules.length} 条`;
  }

  function renderUsers(users) {
    const tbody = $("#userRows");
    const empty = $("#userEmpty");
    tbody.innerHTML = "";
    if (!users.length) {
      empty.hidden = false;
      return;
    }
    empty.hidden = true;
    for (const u of users) {
      const tr = document.createElement("tr");
      const roles = (u.role_ids || []).map(roleName).join(", ") || "—";
      const groups = (u.group_ids || []).map(groupName).join(", ") || "全部";
      const perms = (u.extra_perms || []).map(permLabel).join(", ") || "—";
      tr.innerHTML = `
        <td class="mono" data-label="用户名">${esc(u.username)}</td>
        <td data-label="显示名">${esc(u.display_name || "—")}</td>
        <td data-label="角色">${esc(roles)}</td>
        <td data-label="分组">${esc(groups)}</td>
        <td class="muted-text" data-label="直授权限">${esc(perms)}</td>
        <td data-label="状态">${u.disabled ? '<span class="pill st-muted">禁用</span>' : '<span class="pill st-active">启用</span>'}</td>
        <td class="row-actions">
          <button class="btn ghost sm edit-user" type="button">编辑</button>
          <button class="btn danger sm del-user" type="button">删除</button>
        </td>`;
      tr.querySelector(".edit-user").addEventListener("click", () => openUserDialog(u));
      tr.querySelector(".del-user").addEventListener("click", async () => {
        if (!confirm(`确认删除用户 ${u.username}？`)) return;
        try {
          await api(`/api/v1/users/${encodeURIComponent(u.id)}`, { method: "DELETE" });
          toast("用户已删除");
          refreshAdmin();
        } catch (e) {
          toast(e.message);
        }
      });
      tbody.appendChild(tr);
    }
  }

  function renderRoles(roles) {
    const tbody = $("#roleRows");
    const empty = $("#roleEmpty");
    tbody.innerHTML = "";
    if (!roles.length) {
      empty.hidden = false;
      return;
    }
    empty.hidden = true;
    for (const r of roles) {
      const tr = document.createElement("tr");
      const perms = (r.permissions || []).map(permLabel).join(" · ") || "—";
      const groups = (r.group_ids || []).map(groupName).join(", ") || "不限制";
      tr.innerHTML = `
        <td data-label="角色">
          <div>${esc(r.name)}</div>
          ${r.builtin ? '<div class="muted-text">内置</div>' : ""}
        </td>
        <td class="muted-text" data-label="说明">${esc(r.description || "—")}</td>
        <td class="muted-text" data-label="权限">${esc(perms)}</td>
        <td data-label="分组">${esc(groups)}</td>
        <td class="row-actions">
          <button class="btn ghost sm edit-role" type="button">编辑授权</button>
          ${r.builtin ? "" : '<button class="btn danger sm del-role" type="button">删除</button>'}
        </td>`;
      tr.querySelector(".edit-role").addEventListener("click", () => openRoleDialog(r));
      const del = tr.querySelector(".del-role");
      if (del) {
        del.addEventListener("click", async () => {
          if (!confirm(`确认删除角色 ${r.name}？`)) return;
          try {
            await api(`/api/v1/roles/${encodeURIComponent(r.id)}`, { method: "DELETE" });
            toast("角色已删除");
            refreshAdmin();
          } catch (e) {
            toast(e.message);
          }
        });
      }
      tbody.appendChild(tr);
    }
  }

  function fillChecks(container, items, selected, valueKey, labelFn) {
    container.innerHTML = "";
    for (const item of items) {
      const id = item[valueKey] || item.key || item.id;
      const label = labelFn(item);
      const wrap = document.createElement("label");
      wrap.className = "perm-item";
      wrap.innerHTML = `<input type="checkbox" value="${esc(id)}" ${selected.includes(id) ? "checked" : ""} /><span>${esc(label)}</span>`;
      container.appendChild(wrap);
    }
  }

  function checkedValues(container) {
    return [...container.querySelectorAll("input[type=checkbox]:checked")].map((i) => i.value);
  }

  function openUserDialog(user = null) {
    editingUserId = user?.id || null;
    $("#userDialogTitle").textContent = user ? "编辑用户" : "新建用户";
    $("#uUsername").value = user?.username || "";
    $("#uUsername").disabled = !!user;
    $("#uDisplayName").value = user?.display_name || "";
    $("#uPassword").value = "";
    $("#uPassword").required = !user;
    $("#uPassword").placeholder = user ? "留空则不修改密码" : "至少 6 位";
    $("#uPasswordConfirm").value = "";
    $("#uPasswordConfirm").required = !user;
    $("#uPasswordConfirm").placeholder = user ? "留空则不修改密码" : "再次输入密码";
    $("#uDisabled").checked = !!user?.disabled;
    fillChecks($("#uRoleChecks"), allRoles, user?.role_ids || [], "id", (r) => `${r.name}${r.builtin ? "（内置）" : ""}`);
    fillChecks($("#uGroupChecks"), groupCache, user?.group_ids || [], "id", (g) => g.name);
    fillChecks($("#uPermChecks"), permCatalog, user?.extra_perms || [], "key", (p) => `${p.label}（${p.key}）`);
    $("#userDialog").showModal();
  }

  function openRoleDialog(role = null) {
    editingRoleId = role?.id || null;
    $("#roleDialogTitle").textContent = role ? "编辑角色授权" : "新建角色";
    $("#rName").value = role?.name || "";
    $("#rName").disabled = !!(role && role.builtin);
    $("#rDescription").value = role?.description || "";
    fillChecks($("#rPermChecks"), permCatalog, role?.permissions || [], "key", (p) => `${p.label} — ${p.description || p.key}`);
    fillChecks($("#rGroupChecks"), groupCache, role?.group_ids || [], "id", (g) => g.name);
    $("#roleDialog").showModal();
  }

  function fillChannelStatus(id, ch) {
    const el = $(id);
    if (!ch) {
      el.textContent = "未配置";
      el.className = "channel-status off";
      return;
    }
    if (ch.active) {
      el.textContent = "运行中：已启用且 webhook 有效";
      el.className = "channel-status ok";
    } else if (ch.enabled) {
      el.textContent = "已勾选启用，但 webhook 为空或仍是占位符";
      el.className = "channel-status warn";
    } else {
      el.textContent = "未启用";
      el.className = "channel-status off";
    }
  }

  function syncCooldownUI(cooldown) {
    const presets = ["2h", "4h", "8h", "16h"];
    const v = String(cooldown || "2h").trim();
    const preset = $("#sCooldownPreset");
    const wrap = $("#sCooldownCustomWrap");
    const custom = $("#sCooldownCustom");
    if (!preset) return;
    if (presets.includes(v)) {
      preset.value = v;
      if (wrap) wrap.hidden = true;
      if (custom) custom.value = "";
    } else {
      preset.value = "custom";
      if (wrap) wrap.hidden = false;
      if (custom) custom.value = v;
    }
  }

  function currentCooldownValue() {
    const preset = $("#sCooldownPreset")?.value || "2h";
    if (preset === "custom") return ($("#sCooldownCustom")?.value || "").trim();
    return preset;
  }

  function fillSettings(n) {
    if (!n) return;
    lastGlobalNotification = n;
    $("#sCluster").value = n.cluster || "";
    syncCooldownUI(n.cooldown || "2h");
    $("#sMaxItems").value = n.max_items ?? 10;
    $("#sSendResolved").checked = !!n.send_resolved;
    fillChannelsOnly(n.channels);
    const active = (n.active_notifiers || []).join(", ") || "无";
    $("#settingsHint").textContent = `生效通道：${active} · 保存到 ${n.config_path || "data"}`;
  }

  async function refreshAdmin() {
    if (!hasPerm("page.users") && !hasPerm("page.roles")) return;
    try {
      const tasks = [];
      if (hasPerm("page.users") || hasPerm("page.roles")) {
        tasks.push(api("/api/v1/roles").then((d) => { allRoles = d.roles || []; }));
        tasks.push(api("/api/v1/permissions").then((d) => { permCatalog = d.permissions || []; }));
      }
      if (hasPerm("page.users")) {
        tasks.push(api("/api/v1/users").then((d) => renderUsers(d.users || [])));
      }
      await Promise.all(tasks);
      if (hasPerm("page.roles")) renderRoles(allRoles);
    } catch (e) {
      toast(e.message);
    }
  }

  async function refresh() {
    try {
      const jobs = [];
      if (hasPerm("page.alerts")) {
          jobs.push(api("/api/v1/dashboard").then((dash) => {
          $("#clusterName").textContent = dash.cluster || "控制台";
          $("#mActive").textContent = dash.active_count ?? 0;
          $("#mMutes").textContent = dash.mute_active ?? 0;
          $("#mNotified").textContent = dash.stats?.notified_total ?? 0;
          $("#mMuted").textContent = dash.stats?.muted_total ?? 0;
          $("#mSuppressed").textContent = dash.stats?.suppressed_total ?? 0;
          const channels = (dash.notifiers || []).join(", ") || "未启用通道";
          $("#mMeta").textContent = `${channels} · cooldown ${dash.cooldown || "—"}`;
          renderAlerts(dash.active_alerts || []);
        }));
      }
      if (hasPerm("page.mutes")) {
        jobs.push(api("/api/v1/mutes").then((d) => renderMutes(d.mutes || [])));
      }
      if (hasPerm("page.history")) {
        jobs.push(api("/api/v1/alerts/history?limit=200").then((d) => renderHistory(d.events || [], d.total)));
      }
      if (hasPerm("page.channels")) {
        jobs.push(refreshGroups().then(() => loadChannelScope().catch((e) => toast(e.message))));
      }
      await Promise.all(jobs);
      await refreshGroups();
      await refreshAdmin();
      await refreshDatasources();
      await refreshRules();
    } catch (e) {
      if (e.message !== "未登录") toast("加载失败: " + e.message);
    }
  }

  $$(".tab").forEach((tab) => {
    tab.addEventListener("click", () => {
      if (tab.hidden) return;
      $$(".tab").forEach((t) => t.classList.toggle("active", t === tab));
      $$(".panel").forEach((p) => p.classList.toggle("active", p.id === `panel-${tab.dataset.tab}` && !p.hidden));
    });
  });

  $$("#durationChips .chip").forEach((chip) => {
    chip.addEventListener("click", () => {
      selectedDuration = chip.dataset.duration;
      $$("#durationChips .chip").forEach((c) => c.classList.toggle("active", c === chip));
      if (selectedDuration === "custom") {
        const now = new Date();
        if (!$("#fStartsAt").value) $("#fStartsAt").value = toLocalInput(now);
        if (!$("#fExpiresAt").value) {
          $("#fExpiresAt").value = toLocalInput(new Date(now.getTime() + 4 * 3600 * 1000));
        }
      }
      updatePeriodHint();
    });
  });
  $("#fStartsAt").addEventListener("change", updatePeriodHint);
  $("#fExpiresAt").addEventListener("change", updatePeriodHint);

  $("#btnNewMute")?.addEventListener("click", () => openMuteDialog({ reason: "手动屏蔽" }));
  $("#btnRefresh").addEventListener("click", refresh);
  $("#btnCancelMute").addEventListener("click", () => $("#muteDialog").close());
  $("#btnLogout").addEventListener("click", async () => {
    try { await api("/api/v1/auth/logout", { method: "POST" }); } catch (_) {}
    goLogin();
  });

  $("#btnChangePassword")?.addEventListener("click", () => {
    $("#pwOld").value = "";
    $("#pwNew").value = "";
    $("#pwConfirm").value = "";
    $("#passwordDialog").showModal();
  });
  $("#btnCancelPassword")?.addEventListener("click", () => $("#passwordDialog").close());
  $("#passwordForm")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const oldPassword = $("#pwOld").value;
    const newPassword = $("#pwNew").value;
    const confirm = $("#pwConfirm").value;
    if (newPassword.length < 6) { toast("新密码至少 6 位"); return; }
    if (newPassword !== confirm) { toast("两次输入的新密码不一致"); return; }
    try {
      await api("/api/v1/auth/password", {
        method: "POST",
        body: JSON.stringify({ old_password: oldPassword, new_password: newPassword }),
      });
      $("#passwordDialog").close();
      toast("密码已修改");
    } catch (err) {
      toast(err.message);
    }
  });

  $("#btnNewUser")?.addEventListener("click", () => openUserDialog());
  $("#btnCancelUser")?.addEventListener("click", () => $("#userDialog").close());
  $("#btnNewRole")?.addEventListener("click", () => openRoleDialog());
  $("#btnCancelRole")?.addEventListener("click", () => $("#roleDialog").close());
  $("#btnNewDatasource")?.addEventListener("click", () => openDsDialog());
  $("#btnCancelDs")?.addEventListener("click", () => $("#dsDialog").close());
  $("#btnNewRule")?.addEventListener("click", () => openRuleDialog());
  $("#btnCancelRule")?.addEventListener("click", () => $("#ruleDialog").close());
  $("#btnImportRules")?.addEventListener("click", () => openImportDialog());
  $("#btnCancelImport")?.addEventListener("click", () => $("#importDialog").close());
  $("#btnNewGroup")?.addEventListener("click", () => openGroupDialog());
  $("#btnCancelGroup")?.addEventListener("click", () => $("#groupDialog").close());
  $("#channelScope")?.addEventListener("change", () => {
    loadChannelScope().catch((e) => toast(e.message));
  });

  $("#ruleFilterGroup")?.addEventListener("change", () => {
    ruleFilterGroup = $("#ruleFilterGroup").value;
    applyRuleFilters();
  });
  $("#ruleFilterStatus")?.addEventListener("change", () => {
    ruleFilterStatus = $("#ruleFilterStatus").value;
    applyRuleFilters();
  });
  $("#ruleFilterQ")?.addEventListener("input", () => {
    ruleFilterQ = $("#ruleFilterQ").value || "";
    clearTimeout(window.__ruleFilterT);
    window.__ruleFilterT = setTimeout(applyRuleFilters, 160);
  });
  $("#ruleSelectAll")?.addEventListener("change", () => {
    const on = $("#ruleSelectAll").checked;
    $$("#ruleRows .rule-check").forEach((c) => { c.checked = on; });
    syncRuleSelectionUI();
  });
  $("#btnBatchEnable")?.addEventListener("click", async () => {
    const ids = selectedRuleIDs();
    if (!ids.length) return;
    try {
      const r = await batchRules("enable", ids);
      toast(`已启用 ${r.affected || 0} 条`);
      refreshRules();
    } catch (e) { toast(e.message); }
  });
  $("#btnBatchDisable")?.addEventListener("click", async () => {
    const ids = selectedRuleIDs();
    if (!ids.length) return;
    try {
      const r = await batchRules("disable", ids);
      toast(`已停用 ${r.affected || 0} 条`);
      refreshRules();
    } catch (e) { toast(e.message); }
  });
  $("#btnBatchDelete")?.addEventListener("click", async () => {
    const ids = selectedRuleIDs();
    if (!ids.length) return;
    if (!confirm(`确认删除选中的 ${ids.length} 条规则？此操作不可恢复。`)) return;
    try {
      const r = await batchRules("delete", ids);
      toast(`已删除 ${r.affected || 0} 条`);
      refreshRules();
    } catch (e) { toast(e.message); }
  });
  $("#btnGroupDisable")?.addEventListener("click", async () => {
    if (!ruleFilterGroup) { toast("请先在筛选中选择一个分组"); return; }
    const name = groupName(ruleFilterGroup);
    if (!confirm(`确认停用分组「${name}」下的全部规则？`)) return;
    try {
      const r = await batchRules("disable", null, ruleFilterGroup);
      toast(`已停用 ${r.affected || 0} 条（${name}）`);
      refreshRules();
    } catch (e) { toast(e.message); }
  });
  $("#btnGroupDelete")?.addEventListener("click", async () => {
    if (!ruleFilterGroup) { toast("请先在筛选中选择一个分组"); return; }
    const name = groupName(ruleFilterGroup);
    if (!confirm(`确认删除分组「${name}」下的全部规则？此操作不可恢复。`)) return;
    try {
      const r = await batchRules("delete", null, ruleFilterGroup);
      toast(`已删除 ${r.affected || 0} 条（${name}）`);
      refreshRules();
    } catch (e) { toast(e.message); }
  });
  $("#btnRunQuery")?.addEventListener("click", runQuery);
  $("#btnQueryExample")?.addEventListener("click", () => {
    $("#qPromQL").value = "up";
    $("#qPromQL").focus();
  });
  $("#qView")?.addEventListener("change", () => {
    syncQueryView();
    if (($("#qView").value === "chart") && lastQuerySeries.length) redrawChart();
    else if ($("#qView").value === "chart" && $("#qPromQL").value.trim()) runQuery();
  });
  $("#qRange")?.addEventListener("change", () => {
    if (($("#qView")?.value || "chart") === "chart" && $("#qPromQL").value.trim() && $("#qDatasource").value) {
      runQuery();
    }
  });
  $("#qPromQL")?.addEventListener("keydown", (e) => {
    if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
      e.preventDefault();
      runQuery();
    }
  });
  if (!chartResizeBound) {
    chartResizeBound = true;
    window.addEventListener("resize", () => {
      clearTimeout(window.__qChartT);
      window.__qChartT = setTimeout(redrawChart, 120);
    });
  }
  syncQueryView();
  bindChartHover();

  $("#ruleForm")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const annotations = {};
    const summary = $("#arSummary").value.trim();
    const desc = $("#arDesc").value.trim();
    if (summary) annotations.summary = summary;
    if (desc) annotations.description = desc;
    const payload = {
      name: $("#arName").value.trim(),
      note: $("#arNote").value.trim(),
      group_id: $("#arGroup").value,
      datasource_id: $("#arDatasource").value,
      prom_ql: $("#arPromQL").value.trim(),
      severity: $("#arSeverity").value,
      for: $("#arFor").value.trim() || "0s",
      cooldown: $("#arCooldown").value.trim(),
      labels: parseKV($("#arLabels").value),
      annotations,
      enabled: $("#arEnabled").checked,
    };
    try {
      if (editingRuleId) {
        await api(`/api/v1/alert-rules/${encodeURIComponent(editingRuleId)}`, {
          method: "PUT", body: JSON.stringify(payload),
        });
        toast("规则已更新");
      } else {
        await api("/api/v1/alert-rules", { method: "POST", body: JSON.stringify(payload) });
        toast("规则已创建");
      }
      $("#ruleDialog").close();
      refreshRules();
    } catch (err) {
      toast(err.message);
    }
  });

  $("#btnLoadPromRules")?.addEventListener("click", async () => {
    const id = $("#importDatasource").value;
    if (!id) { toast("请选择数据源"); return; }
    try {
      const d = await api(`/api/v1/datasources/${encodeURIComponent(id)}/rules`);
      promImportRules = d.rules || [];
      renderImportList(promImportRules);
    } catch (e) {
      toast(e.message);
    }
  });

  $("#btnSelectAllProm")?.addEventListener("click", () => {
    $$("#importList .import-check").forEach((c) => { c.checked = true; });
  });

  $("#importForm")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const names = $$("#importList .import-check").filter((c) => c.checked).map((c) => c.value);
    if (!names.length) { toast("请至少勾选一条规则"); return; }
    try {
      const r = await api("/api/v1/alert-rules/import", {
        method: "POST",
        body: JSON.stringify({
          datasource_id: $("#importDatasource").value,
          group_id: $("#importGroup").value,
          names,
          enabled: $("#importEnabled").checked,
        }),
      });
      toast(`已导入 ${r.imported || 0} 条` + (r.skipped ? `，跳过 ${r.skipped}` : ""));
      $("#importDialog").close();
      refreshRules();
    } catch (err) {
      toast(err.message);
    }
  });

  $("#btnTestDs")?.addEventListener("click", async () => {
    const body = {
      name: $("#dsName").value.trim() || "probe",
      url: $("#dsURL").value.trim(),
      username: $("#dsUsername").value.trim(),
      password: $("#dsPassword").value,
    };
    if (!body.url) {
      toast("请先填写 Prometheus URL");
      return;
    }
    try {
      let r;
      if (editingDsId && !body.password) {
        r = await api(`/api/v1/datasources/${encodeURIComponent(editingDsId)}/test`, { method: "POST" });
      } else {
        r = await api("/api/v1/datasources/test", { method: "POST", body: JSON.stringify(body) });
      }
      $("#dsTestHint").textContent = r.ok
        ? `${r.message} · 告警规则 ${r.alert_rules} 条 · ${r.latency_ms}ms`
        : r.message;
      toast(r.message);
    } catch (e) {
      $("#dsTestHint").textContent = e.message;
      toast(e.message);
    }
  });

  $("#dsForm")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const payload = {
      name: $("#dsName").value.trim(),
      url: $("#dsURL").value.trim(),
      username: $("#dsUsername").value.trim(),
      enabled: $("#dsEnabled").checked,
    };
    const pwd = $("#dsPassword").value;
    try {
      if (editingDsId) {
        const body = {
          name: payload.name,
          url: payload.url,
          username: payload.username,
          enabled: payload.enabled,
        };
        if (pwd) body.password = pwd;
        await api(`/api/v1/datasources/${encodeURIComponent(editingDsId)}`, {
          method: "PUT", body: JSON.stringify(body),
        });
        toast("数据源已更新");
      } else {
        if (pwd) payload.password = pwd;
        await api("/api/v1/datasources", { method: "POST", body: JSON.stringify(payload) });
        toast("数据源已添加");
      }
      $("#dsDialog").close();
      refreshDatasources();
    } catch (err) {
      toast(err.message);
    }
  });

  $("#channelForm")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const scope = $("#channelScope")?.value || "global";
    const channels = {
      feishu: { enabled: $("#feishuEnabled").checked, webhook_url: $("#feishuURL").value.trim() },
      dingtalk: { enabled: $("#dingtalkEnabled").checked, webhook_url: $("#dingtalkURL").value.trim() },
      wechat: { enabled: $("#wechatEnabled").checked, webhook_url: $("#wechatURL").value.trim() },
    };
    try {
      if (scope === "global") {
        const body = {
          cluster: $("#sCluster").value.trim(),
          cooldown: currentCooldownValue(),
          send_resolved: $("#sSendResolved").checked,
          max_items: Number($("#sMaxItems").value) || 10,
          channels,
        };
        const res = await api("/api/v1/settings/notification", { method: "PUT", body: JSON.stringify(body) });
        fillSettings(res.notification);
        toast(`已保存，生效通道：${(res.active_notifiers || []).join(", ") || "无"}`);
      } else {
        await api(`/api/v1/groups/${encodeURIComponent(scope)}/channels`, {
          method: "PUT", body: JSON.stringify({ channels }),
        });
        toast(`已保存分组「${groupName(scope)}」通知通道`);
        await refreshGroups();
        await loadChannelScope();
      }
      refresh();
    } catch (err) {
      toast(err.message);
    }
  });

  $("#sCooldownPreset")?.addEventListener("change", () => {
    const wrap = $("#sCooldownCustomWrap");
    if (wrap) wrap.hidden = $("#sCooldownPreset").value !== "custom";
  });

  $("#muteForm")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const body = {
      alertname: $("#fAlertname").value.trim(),
      hostname: $("#fHostname").value.trim(),
      instance: $("#fInstance").value.trim(),
      reason: $("#fReason").value.trim(),
    };
    if (selectedDuration === "custom") {
      const starts = fromLocalInput($("#fStartsAt").value);
      const ends = fromLocalInput($("#fExpiresAt").value);
      if (!starts || !ends) { toast("请填写完整的开始与结束时间"); return; }
      if (new Date(ends) <= new Date(starts)) { toast("结束时间必须晚于开始时间"); return; }
      body.starts_at = starts;
      body.expires_at = ends;
    } else if (selectedDuration) {
      body.duration = selectedDuration;
    }
    try {
      await api("/api/v1/mutes", { method: "POST", body: JSON.stringify(body) });
      $("#muteDialog").close();
      toast("屏蔽规则已创建");
      refresh();
    } catch (err) {
      toast(err.message);
    }
  });

  $("#userForm")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const payload = {
      username: $("#uUsername").value.trim(),
      display_name: $("#uDisplayName").value.trim(),
      role_ids: checkedValues($("#uRoleChecks")),
      group_ids: checkedValues($("#uGroupChecks")),
      extra_perms: checkedValues($("#uPermChecks")),
      disabled: $("#uDisabled").checked,
    };
    const pwd = $("#uPassword").value;
    const pwdConfirm = $("#uPasswordConfirm").value;
    if (pwd || pwdConfirm) {
      if (pwd.length < 6) { toast("密码至少 6 位"); return; }
      if (pwd !== pwdConfirm) { toast("两次输入的密码不一致"); return; }
    }
    try {
      if (editingUserId) {
        const body = {
          display_name: payload.display_name,
          role_ids: payload.role_ids,
          group_ids: payload.group_ids,
          extra_perms: payload.extra_perms,
          disabled: payload.disabled,
        };
        if (pwd) body.password = pwd;
        await api(`/api/v1/users/${encodeURIComponent(editingUserId)}`, {
          method: "PUT", body: JSON.stringify(body),
        });
        toast(pwd ? "用户已更新（含密码）" : "用户已更新");
      } else {
        if (!pwd) { toast("请填写密码"); return; }
        payload.password = pwd;
        await api("/api/v1/users", { method: "POST", body: JSON.stringify(payload) });
        toast("用户已创建");
      }
      $("#userDialog").close();
      refreshAdmin();
    } catch (err) {
      toast(err.message);
    }
  });

  $("#roleForm")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const payload = {
      name: $("#rName").value.trim(),
      description: $("#rDescription").value.trim(),
      permissions: checkedValues($("#rPermChecks")),
      group_ids: checkedValues($("#rGroupChecks")),
    };
    try {
      if (editingRoleId) {
        await api(`/api/v1/roles/${encodeURIComponent(editingRoleId)}`, {
          method: "PUT",
          body: JSON.stringify(payload),
        });
        toast("角色已更新");
      } else {
        await api("/api/v1/roles", { method: "POST", body: JSON.stringify(payload) });
        toast("角色已创建");
      }
      $("#roleDialog").close();
      refreshAdmin();
    } catch (err) {
      toast(err.message);
    }
  });

  $("#groupForm")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const payload = {
      name: $("#gName").value.trim(),
      description: $("#gDescription").value.trim(),
    };
    try {
      if (editingGroupId) {
        await api(`/api/v1/groups/${encodeURIComponent(editingGroupId)}`, {
          method: "PUT", body: JSON.stringify(payload),
        });
        toast("分组已更新");
      } else {
        await api("/api/v1/groups", { method: "POST", body: JSON.stringify(payload) });
        toast("分组已创建");
      }
      $("#groupDialog").close();
      refreshGroups();
    } catch (err) {
      toast(err.message);
    }
  });

  async function boot() {
    if (!token()) {
      goLogin();
      return;
    }
    try {
      me = await api("/api/v1/auth/me");
      applyPermissionUI();
      await refresh();
      setInterval(refresh, 15000);
    } catch (_) {
      goLogin();
    }
  }

  boot();
})();
