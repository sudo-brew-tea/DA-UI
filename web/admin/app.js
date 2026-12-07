// SPDX-License-Identifier: AGPL-3.0-or-later
const AdminApp = {
  authed: false,
  mode: DAUI.defaultViewMode('daui_admin_mode'),
  activeTab: 'overview',
  otherSub: 'tfa',
  stats: null,
  uptimeSec: 0,
  uptimeTimer: null,
  pickedFile: null,
  manualChecks: { c1: false, c2: false, c3: false, c4: false },

  async init() {
    try {
      const saved = JSON.parse(localStorage.getItem('daui_admin_manual_checks') || 'null');
      if (saved && typeof saved === 'object') this.manualChecks = Object.assign(this.manualChecks, saved);
    } catch (_) {}

    await DAUI.initI18n('langMount', () => {
      this.applyModeClass();
      if (this.authed) {
        if (this.stats) {
          this.renderStats();
          this.renderChecklist();
          this.renderQuickUrls();
        }
        if (this.activeTab === 'users') this.loadUsers();
        if (this.activeTab === 'discord') this.loadDiscordCfg();
        if (this.activeTab === 'other' && this.otherSub === 'tfa') this.load2FAStatus();
      }
    });

    this.applyModeClass();
    this.setupDropzone();
    await this.checkAuth();
  },

  applyModeClass() {
    const shell = document.getElementById('appShell');
    shell.classList.toggle('mode-desktop', this.mode === 'desktop');
    shell.classList.toggle('mode-mobile', this.mode === 'mobile');
    const btn = document.getElementById('modeBtn');
    if (btn) {
      btn.textContent = this.mode === 'desktop' ? DAUI.t('to_mobile', '📱 Mobile') : DAUI.t('to_desktop', '🖥️ Desktop');
    }
  },

  toggleMode() {
    this.mode = this.mode === 'desktop' ? 'mobile' : 'desktop';
    try { localStorage.setItem('daui_admin_mode', this.mode); } catch (_) {}
    this.applyModeClass();
    DAUI.toast(this.mode === 'mobile' ? DAUI.t('mode_switched_mobile') : DAUI.t('mode_switched_desktop'), 'ok', 2000);
  },

  async checkAuth() {
    const { ok, data } = await DAUI.api('/api/auth/me');
    if (ok && data && data.role === 'admin') {
      this.authed = true;
      document.getElementById('loginBox').classList.add('hidden');
      document.getElementById('panelBox').classList.remove('hidden');
      document.getElementById('logoutBtn').classList.remove('hidden');
      document.getElementById('modeBtn').classList.remove('hidden');
      await this.loadStats();
      this.startUptimeTick();
    } else {
      this.authed = false;
      document.getElementById('loginBox').classList.remove('hidden');
      document.getElementById('panelBox').classList.add('hidden');
      document.getElementById('logoutBtn').classList.add('hidden');
      document.getElementById('modeBtn').classList.add('hidden');
    }
  },

  startUptimeTick() {
    if (this.uptimeTimer) clearInterval(this.uptimeTimer);
    this.uptimeTimer = setInterval(() => {
      if (!this.authed) return;
      this.uptimeSec++;
      const el = document.getElementById('kpiUptimeVal');
      if (el) el.textContent = DAUI.formatUptime(this.uptimeSec);
    }, 1000);
  },

  async login() {
    const msg = document.getElementById('loginMsg');
    const payload = {
      username: document.getElementById('lUser').value,
      password: document.getElementById('lPass').value,
    };
    const totp = document.getElementById('lTotp').value.trim();
    if (totp) payload.totp_code = totp;

    const { ok, data } = await DAUI.api('/api/auth/login', { method: 'POST', json: payload });
    if (!ok) {
      if (data.require_totp) document.getElementById('lTotpWrap').classList.remove('hidden');
      return DAUI.showMsg(msg, data.detail || DAUI.t('login_failed'), true);
    }
    if (data.role !== 'admin') {
      return DAUI.showMsg(msg, DAUI.t('admin_only_err'), true);
    }
    location.reload();
  },

  async logout() {
    await DAUI.api('/api/auth/logout', { method: 'POST' });
    location.reload();
  },

  switchTab(name) {
    this.activeTab = name;
    ['overview', 'users', 'discord', 'other'].forEach(t => {
      document.getElementById('tab-' + t).classList.toggle('hidden', t !== name);
    });
    document.querySelectorAll('.nav-tab, .bnav-btn').forEach(b => {
      b.classList.toggle('active', b.dataset.tab === name);
    });
    if (name === 'overview') this.loadStats();
    if (name === 'users') this.loadUsers();
    if (name === 'discord') this.loadDiscordCfg();
    if (name === 'other') this.loadOtherSubData(this.otherSub);
  },

  setOtherSub(sub) {
    this.otherSub = sub;
    ['tfa', 'defimg', 'backup', 'portal', 'rootcfg'].forEach(s => {
      document.getElementById('sub-' + s).classList.toggle('hidden', s !== sub);
    });
    document.querySelectorAll('.sub-pill').forEach(b => {
      b.classList.toggle('active', b.dataset.sub === sub);
    });
    this.loadOtherSubData(sub);
  },

  loadOtherSubData(sub) {
    if (sub === 'tfa') { this.load2FAStatus(); this.loadAuditLogs(); }
    if (sub === 'defimg') this.renderDefaultImgPreview();
    if (sub === 'backup') this.renderQuickUrls();
    if (sub === 'portal') this.loadPortal();
    if (sub === 'rootcfg') this.loadRootCfg();
  },

  jumpTo(tab, sub) {
    this.switchTab(tab);
    if (tab === 'other' && sub) this.setOtherSub(sub);
    window.scrollTo({ top: 0, behavior: 'smooth' });
  },

  /* ================= Tab 1: Overview KPI + Config Checklist ================= */
  async loadStats() {
    const { ok, data } = await DAUI.api('/api/admin/stats');
    if (!ok) {
      DAUI.toast(data.detail || DAUI.t('action_failed'), 'err');
      return;
    }
    this.stats = data;
    this.uptimeSec = Number(data.uptime_sec) || 0;

    if (data.version) {
      const vb = document.getElementById('verBadge');
      if (vb) vb.textContent = data.version;
      const rv = document.getElementById('repoVerText');
      if (rv) rv.textContent = data.version;
      const fv = document.getElementById('footerVer');
      if (fv) fv.textContent = data.version;
    }
    const sb = document.getElementById('schemaBadge');
    if (sb) sb.textContent = `SQLite WAL · Schema v${data.schema_version || 1}`;

    this.renderStats();
    this.renderChecklist();
    this.renderQuickUrls();
    this.renderDefaultImgPreview();
  },

  renderStats() {
    const d = this.stats;
    if (!d) return;
    const grid = document.getElementById('statsGrid');
    grid.innerHTML = '';

    const cards = [
      { label: DAUI.t('stat_users'), icon: '👥', html: `${d.total_users}` },
      { label: DAUI.t('stat_bound'), icon: '🔗', html: `${d.bound_users} <span class="muted">/ ${d.total_users}</span>` },
      { label: DAUI.t('stat_live'), icon: '📡', html: `${d.active_instances > 0 ? '<span class="pulse-dot"></span>' : ''}${d.active_instances} <span class="badge ${d.active_instances > 0 ? 'ok' : ''}">LIVE</span>` },
      { label: DAUI.t('stat_rules'), icon: '🎮', html: `<span class="badge ${d.rule_a_enabled ? 'ok' : 'err'}">A:${d.rule_a_enabled ? 'ON' : 'OFF'}</span><span class="badge ${d.rule_b_enabled ? 'dc' : 'err'}">B:${d.rule_b_enabled ? 'ON' : 'OFF'}</span>` },
      { label: DAUI.t('stat_images'), icon: '🖼️', html: `${d.total_images}` },
      { label: DAUI.t('stat_schedules'), icon: '⏰', html: `${d.active_schedules}` },
      { label: DAUI.t('stat_key_src'), icon: '🔐', html: `<span>${DAUI.esc(d.master_key_src)}</span><span class="badge ok">${DAUI.esc(DAUI.t('adm_key_isolated'))}</span>` },
      { label: DAUI.t('stat_uptime'), icon: '⏱️', html: `<span id="kpiUptimeVal" style="font-size:15px">${DAUI.formatUptime(this.uptimeSec)}</span>` },
    ];
    cards.forEach(c => {
      const box = document.createElement('div');
      box.className = 'kpi-card';
      box.innerHTML = `<div class="kpi-head"><span>${DAUI.esc(c.label)}</span><span>${c.icon}</span></div><div class="kpi-val">${c.html}</div>`;
      grid.appendChild(box);
    });
  },

  renderChecklist() {
    const d = this.stats;
    if (!d) return;
    const dom = d.domain || location.host;
    const autoItems = [
      { ok: true, text: `${DAUI.t('adm_chk_a1')} (${d.master_key_src})`, tab: 'other', sub: 'backup' },
      { ok: !!d.discord_creds_ready, text: DAUI.t('adm_chk_a2'), tab: 'discord', sub: '' },
      { ok: !!d.rule_a_enabled, text: DAUI.t('adm_chk_a3'), tab: 'discord', sub: '' },
      { ok: !!d.rule_b_enabled, text: DAUI.t('adm_chk_a4'), tab: 'discord', sub: '' },
      { ok: !!d.totp_enabled, text: DAUI.t('adm_chk_a5'), tab: 'other', sub: 'tfa' },
      { ok: (d.bound_users || 0) > 0, text: DAUI.t('adm_chk_a6'), tab: 'users', sub: '' },
    ];
    const manualItems = [
      { key: 'c1', text: DAUI.t('adm_chk_m1'), copyVal: '' },
      { key: 'c2', text: DAUI.t('adm_chk_m2'), copyVal: `https://${dom}/app/callback` },
      { key: 'c3', text: DAUI.t('adm_chk_m3'), copyVal: `https://${dom}/app` },
      { key: 'c4', text: DAUI.t('adm_chk_m4'), copyVal: `${dom}/activity` },
    ];

    const doneCount = autoItems.filter(i => i.ok).length + manualItems.filter(i => this.manualChecks[i.key]).length;
    const total = autoItems.length + manualItems.length;
    const pct = Math.round((doneCount / total) * 100);
    const remain = total - doneCount;

    document.getElementById('progTitle').textContent = `${DAUI.t('adm_prog_prefix')} ${doneCount} / ${total} (${pct}%)`;
    const pill = document.getElementById('progPill');
    pill.textContent = remain === 0 ? DAUI.t('adm_prog_all_done') : DAUI.t('adm_prog_remain').replace('{n}', String(remain));
    pill.className = remain === 0 ? 'badge ok' : 'badge warn';
    document.getElementById('progFill').style.width = pct + '%';

    const autoBox = document.getElementById('autoCheckList');
    autoBox.innerHTML = '';
    autoItems.forEach(item => {
      const row = document.createElement('div');
      row.className = 'check-row ' + (item.ok ? 'done' : 'todo');
      row.innerHTML = `
        <div class="check-left">
          <span class="check-icon">${item.ok ? '✅' : '⚠️'}</span>
          <div class="check-text">${DAUI.esc(item.text)}</div>
        </div>
        <div class="flex items-center gap-2">
          <span class="badge ${item.ok ? 'ok' : 'warn'}">${DAUI.esc(item.ok ? DAUI.t('adm_chk_ready') : DAUI.t('adm_chk_pending'))}</span>
          <button type="button" class="sec xs">${DAUI.esc(DAUI.t('adm_chk_go'))}</button>
        </div>`;
      row.querySelector('button').onclick = () => this.jumpTo(item.tab, item.sub);
      autoBox.appendChild(row);
    });

    const manBox = document.getElementById('manualCheckList');
    manBox.innerHTML = '';
    manualItems.forEach(item => {
      const checked = !!this.manualChecks[item.key];
      const row = document.createElement('div');
      row.className = 'check-row ' + (checked ? 'done' : 'todo');

      const lbl = document.createElement('label');
      lbl.className = 'check-left';
      lbl.style.cssText = 'margin:0;cursor:pointer';
      const chk = document.createElement('input');
      chk.type = 'checkbox';
      chk.className = 'manual-chk';
      chk.checked = checked;
      chk.onchange = () => {
        this.manualChecks[item.key] = chk.checked;
        try { localStorage.setItem('daui_admin_manual_checks', JSON.stringify(this.manualChecks)); } catch (_) {}
        this.renderChecklist();
      };
      const txt = document.createElement('div');
      txt.className = 'check-text';
      txt.textContent = item.text + (item.copyVal ? ` (${item.copyVal}) ` : ' ');
      const tag = document.createElement('span');
      tag.className = 'uncheckable-tag';
      tag.textContent = DAUI.t('adm_chk_uncheckable');
      txt.appendChild(tag);
      lbl.appendChild(chk);
      lbl.appendChild(txt);
      row.appendChild(lbl);

      if (item.copyVal) {
        const bCopy = document.createElement('button');
        bCopy.type = 'button';
        bCopy.className = 'sec xs';
        bCopy.textContent = DAUI.t('copy');
        bCopy.onclick = () => DAUI.copyText(item.copyVal, bCopy);
        row.appendChild(bCopy);
      }
      manBox.appendChild(row);
    });
  },

  renderQuickUrls() {
    const d = this.stats;
    const box = document.getElementById('quickUrls');
    if (!d || !box) return;
    const rows = [
      [DAUI.t('adm_url_admin'), `https://${d.domain}${d.admin_path}`],
      [DAUI.t('adm_url_app'), `https://${d.domain}/app`],
      ['OAuth2 Callback', `https://${d.domain}/app/callback`],
      [DAUI.t('adm_url_rule_b'), `${d.domain}/activity`],
    ];
    box.innerHTML = '';
    rows.forEach(([lbl, val]) => {
      const div = document.createElement('div');
      div.className = 'flex justify-between items-center wrap-flex gap-2 mb-2';
      const sp = document.createElement('span');
      sp.className = 'muted';
      sp.textContent = lbl + ': ';
      const cd = document.createElement('code');
      cd.textContent = val;
      sp.appendChild(cd);
      const b = document.createElement('button');
      b.type = 'button';
      b.className = 'sec xs';
      b.textContent = DAUI.t('copy');
      b.onclick = () => DAUI.copyText(val, b);
      div.appendChild(sp);
      div.appendChild(b);
      box.appendChild(div);
    });
  },

  /* ================= Global Default Image (Dropzone) ================= */
  setupDropzone() {
    const dz = document.getElementById('imgDropzone');
    if (!dz) return;
    ['dragenter', 'dragover'].forEach(ev => dz.addEventListener(ev, e => { e.preventDefault(); dz.classList.add('drag'); }));
    ['dragleave', 'drop'].forEach(ev => dz.addEventListener(ev, e => { e.preventDefault(); dz.classList.remove('drag'); }));
    dz.addEventListener('drop', e => {
      const f = e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0];
      if (f) this.previewPickedFile(f);
    });
  },

  onDefImgPicked(e) {
    const f = e.target.files && e.target.files[0];
    if (f) this.previewPickedFile(f);
  },

  previewPickedFile(file) {
    this.pickedFile = file;
    const reader = new FileReader();
    reader.onload = () => {
      const img = document.getElementById('defImgPreview');
      const emp = document.getElementById('defImgEmpty');
      img.src = reader.result;
      img.classList.remove('hidden');
      emp.classList.add('hidden');
      document.getElementById('defImgMeta').textContent = `${file.name} · ${(file.size / 1024).toFixed(1)} KB`;
      DAUI.toast(DAUI.t('adm_defimg_ready'), 'ok');
    };
    reader.readAsDataURL(file);
  },

  renderDefaultImgPreview() {
    if (this.pickedFile) return;
    const d = this.stats;
    if (!d) return;
    const img = document.getElementById('defImgPreview');
    const emp = document.getElementById('defImgEmpty');
    const meta = document.getElementById('defImgMeta');
    if (d.default_png_url) {
      img.onerror = () => {
        img.classList.add('hidden');
        emp.classList.remove('hidden');
        DAUI.toast(DAUI.t('pv_img_err') + (d.default_png || d.default_png_url), 'err');
      };
      DAUI.setImgIfChanged(img, d.default_png_url, Date.now());
      emp.classList.add('hidden');
      meta.textContent = d.default_png || d.default_png_url;
    } else {
      img.onerror = null;
      img.classList.add('hidden');
      emp.classList.remove('hidden');
      meta.textContent = DAUI.t('adm_defimg_none');
    }
  },

  async uploadDefaultImg() {
    const msg = document.getElementById('defImgMsg');
    const inp = document.getElementById('adminImgFile');
    const f = this.pickedFile || (inp.files && inp.files[0]);
    if (!f) return DAUI.showMsg(msg, DAUI.t('msg_pick_img'), true);
    const fd = new FormData();
    fd.append('file', f);
    const { ok, data } = await DAUI.api('/api/admin/upload/image', { method: 'POST', body: fd });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('upload_failed'), true);
    this.pickedFile = null;
    inp.value = '';
    DAUI.showMsg(msg, `${DAUI.t('adm_defimg_ok')} (${data.filename})`);
    await this.loadStats();
  },

  /* ================= Tab 2: Users (Desktop Table + Mobile Cards) ================= */
  async loadUsers() {
    const { ok, data } = await DAUI.api('/api/admin/users');
    if (!ok) return;
    const tbody = document.getElementById('userRows');
    const mob = document.getElementById('userMobileCards');
    tbody.innerHTML = '';
    mob.innerHTML = '';

    (data.users || []).forEach(u => {
      const subUrl = `https://${data.domain}/u/${u.slug}`;
      const dcInfo = u.discord_username
        ? `@${u.discord_username} (${u.active_count}/${data.max_active_instances} LIVE)`
        : DAUI.t('unbound');

      const buildPerms = () => {
        const wrap = document.createElement('div');
        wrap.className = 'row-actions';
        if (u.role === 'admin') {
          const sp = document.createElement('span');
          sp.className = 'muted';
          sp.textContent = DAUI.t('adm_perm_all');
          wrap.appendChild(sp);
        } else {
          const bShow = document.createElement('button');
          bShow.type = 'button';
          bShow.className = (u.allow_show_json ? 'on' : 'sec') + ' xs';
          bShow.textContent = `${DAUI.t('adm_lbl_src')}:${u.allow_show_json ? DAUI.t('on') : DAUI.t('off')}`;
          bShow.onclick = () => this.patchUser(u.id, { allow_show_json: !u.allow_show_json });
          const bMan = document.createElement('button');
          bMan.type = 'button';
          bMan.className = (u.allow_manual_json ? 'on' : 'sec') + ' xs';
          bMan.textContent = `${DAUI.t('adm_lbl_man')}:${u.allow_manual_json ? DAUI.t('on') : DAUI.t('off')}`;
          bMan.onclick = () => this.patchUser(u.id, { allow_manual_json: !u.allow_manual_json });
          wrap.appendChild(bShow);
          wrap.appendChild(bMan);
        }
        return wrap;
      };

      const buildActions = () => {
        const wrap = document.createElement('div');
        wrap.className = 'row-actions';
        const mkLink = document.createElement('a');
        mkLink.className = 'btn sec xs';
        mkLink.href = `/u/${encodeURIComponent(u.slug)}`;
        mkLink.target = '_blank';
        mkLink.textContent = DAUI.t('enter');
        wrap.appendChild(mkLink);

        const bCopy = document.createElement('button');
        bCopy.type = 'button';
        bCopy.className = 'sec xs';
        bCopy.textContent = DAUI.t('copy');
        bCopy.onclick = () => DAUI.copyText(subUrl, bCopy);
        wrap.appendChild(bCopy);

        const bPw = document.createElement('button');
        bPw.type = 'button';
        bPw.className = 'sec xs';
        bPw.textContent = DAUI.t('change_pw');
        bPw.onclick = () => this.openResetPassModal(u);
        wrap.appendChild(bPw);

        if (u.active_count > 0) {
          const bStop = document.createElement('button');
          bStop.type = 'button';
          bStop.className = 'warn xs';
          bStop.textContent = DAUI.t('force_stop');
          bStop.onclick = () => this.forceStopUser(u.id);
          wrap.appendChild(bStop);
        }
        if (u.totp_enabled && u.role !== 'admin') {
          const b2fa = document.createElement('button');
          b2fa.type = 'button';
          b2fa.className = 'warn xs';
          b2fa.textContent = DAUI.t('adm_reset_2fa_btn');
          b2fa.onclick = () => this.resetUser2FA(u.id, u.username);
          wrap.appendChild(b2fa);
        }
        if (u.role !== 'admin') {
          const bTog = document.createElement('button');
          bTog.type = 'button';
          bTog.className = 'sec xs';
          bTog.textContent = u.is_active ? DAUI.t('disable') : DAUI.t('enable');
          bTog.onclick = () => this.patchUser(u.id, { is_active: !u.is_active });
          wrap.appendChild(bTog);

          const bDel = document.createElement('button');
          bDel.type = 'button';
          bDel.className = 'danger xs';
          bDel.textContent = DAUI.t('delete');
          bDel.onclick = () => this.deleteUser(u.id, u.username);
          wrap.appendChild(bDel);
        }
        return wrap;
      };

      // Desktop Row
      const tr = document.createElement('tr');
      const tdId = document.createElement('td'); tdId.textContent = u.id;
      const tdUser = document.createElement('td');
      tdUser.innerHTML = `<strong>${DAUI.esc(u.username)}</strong> <span class="muted">(${DAUI.esc(u.role)})${u.is_active ? '' : ' [OFF]'}${u.totp_enabled ? ' 🔐' : ''}</span>`;
      const tdSlug = document.createElement('td');
      tdSlug.innerHTML = `<code>${DAUI.esc(u.slug)}</code>`;
      const tdDc = document.createElement('td');
      tdDc.textContent = dcInfo;
      if (u.last_error) {
        const errDiv = document.createElement('div');
        errDiv.className = 'muted';
        errDiv.style.color = '#fca5a5';
        errDiv.textContent = u.last_error;
        tdDc.appendChild(errDiv);
      }
      const tdPerm = document.createElement('td'); tdPerm.appendChild(buildPerms());
      const tdAct = document.createElement('td'); tdAct.appendChild(buildActions());
      tr.append(tdId, tdUser, tdSlug, tdDc, tdPerm, tdAct);
      tbody.appendChild(tr);

      // Mobile Stacked Card
      const card = document.createElement('div');
      card.className = 'sec-box';
      card.style.marginTop = '0';
      const head = document.createElement('div');
      head.className = 'flex justify-between items-center wrap-flex gap-2';
      head.innerHTML = `<strong>${DAUI.esc(u.username)} <span class="muted">(${DAUI.esc(u.role)})${u.totp_enabled ? ' 🔐' : ''}</span></strong><code>${DAUI.esc(u.slug)}</code>`;
      const dcEl = document.createElement('div');
      dcEl.className = 'muted mt-1';
      dcEl.textContent = 'Discord: ' + dcInfo;
      const permWrap = buildPerms(); permWrap.classList.add('mt-2');
      const actWrap = buildActions(); actWrap.classList.add('mt-2');
      card.append(head, dcEl, permWrap, actWrap);
      mob.appendChild(card);
    });
  },

  openResetPassModal(u) {
    const wrap = document.createElement('div');
    const lbl = document.createElement('label');
    lbl.textContent = DAUI.t('adm_prompt_new_pw') + u.username;
    const inp = document.createElement('input');
    inp.type = 'password';
    inp.placeholder = '••••••';
    const row = document.createElement('div');
    row.className = 'flex justify-between gap-2 mt-3';
    const bCancel = document.createElement('button');
    bCancel.type = 'button'; bCancel.className = 'sec w-full'; bCancel.textContent = DAUI.t('cancel');
    bCancel.onclick = () => DAUI.closeModal(false);
    const bOk = document.createElement('button');
    bOk.type = 'button'; bOk.className = 'ok w-full'; bOk.textContent = DAUI.t('confirm');
    bOk.onclick = async () => {
      const pw = inp.value.trim();
      if (pw.length < 6) return DAUI.toast(DAUI.t('sub_pw_too_short'), 'err');
      DAUI.closeModal(true);
      await this.patchUser(u.id, { password: pw });
    };
    row.append(bCancel, bOk);
    wrap.append(lbl, inp, row);
    DAUI.openModal(`${DAUI.t('change_pw')}: ${u.username}`, wrap);
    setTimeout(() => inp.focus(), 50);
  },

  async createUser() {
    const msg = document.getElementById('createMsg');
    const body = {
      username: document.getElementById('nUser').value.trim(),
      password: document.getElementById('nPass').value,
      slug: document.getElementById('nSlug').value.trim(),
      allow_show_json: document.getElementById('nShowJson').checked,
      allow_manual_json: document.getElementById('nManualJson').checked,
    };
    const { ok, data } = await DAUI.api('/api/admin/users', { method: 'POST', json: body });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('create_failed'), true);
    DAUI.showMsg(msg, `${DAUI.t('adm_user_created')}${data.subpanel_url}`);
    document.getElementById('nUser').value = '';
    document.getElementById('nPass').value = '';
    document.getElementById('nSlug').value = '';
    await this.loadUsers();
    await this.loadStats();
  },

  async patchUser(id, payload) {
    const msg = document.getElementById('listMsg');
    const { ok, data } = await DAUI.api('/api/admin/users/' + id, { method: 'PATCH', json: payload });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('save_failed'), true);
    DAUI.showMsg(msg, DAUI.t('msg_saved'));
    await this.loadUsers();
  },

  async forceStopUser(id) {
    await DAUI.api(`/api/admin/users/${id}/stop-presence`, { method: 'POST' });
    DAUI.toast(DAUI.t('msg_stopped_all'), 'warn');
    await this.loadUsers();
    await this.loadStats();
  },

  async resetUser2FA(id, username) {
    const yes = await DAUI.confirm(
      DAUI.t('adm_reset_2fa_btn'),
      DAUI.t('adm_reset_2fa_confirm') + username,
      { btnClass: 'warn' }
    );
    if (!yes) return;
    await this.patchUser(id, { reset_2fa: true });
  },

  async deleteUser(id, username) {
    const yes = await DAUI.confirm(DAUI.t('delete'), DAUI.t('adm_del_confirm') + username, { btnClass: 'danger' });
    if (!yes) return;
    const { ok, data } = await DAUI.api('/api/admin/users/' + id, { method: 'DELETE' });
    if (!ok) return DAUI.toast(data.detail || DAUI.t('action_failed'), 'err');
    DAUI.toast(`${DAUI.t('delete')}: ${username}`, 'warn');
    await this.loadUsers();
    await this.loadStats();
  },

  /* ================= Tab 3: Discord A / B ================= */
  async loadDiscordCfg() {
    const { ok, data } = await DAUI.api('/api/admin/discord-config');
    if (!ok) return;
    document.getElementById('dcClientId').value = data.client_id || '';
    document.getElementById('dcClientSecret').value = '';
    document.getElementById('dcSecretHint').textContent = data.has_client_secret ? DAUI.t('adm_secret_set') : DAUI.t('adm_secret_unset');
    document.getElementById('dcScope').value = data.oauth_scope || 'openid sdk.social_layer_presence';
    document.getElementById('dcInterval').value = data.keepalive_interval_sec || 120;
    document.getElementById('dcRuleA').checked = !!data.rule_a_enabled;
    document.getElementById('dcRuleB').checked = !!data.rule_b_enabled;

    const urlBox = document.getElementById('dcUrlBox');
    urlBox.innerHTML = '';
    [
      ['OAuth2 Redirect URI', data.redirect_uri || ''],
      ['Connection Entrypoint URL', data.entrypoint_url || ''],
      ['Rule B URL Mapping (/)', data.rule_b_mapping_target || ''],
    ].forEach(([lbl, val]) => {
      const row = document.createElement('div');
      row.className = 'flex items-center justify-between wrap-flex gap-2 mb-2';
      const sp = document.createElement('span');
      sp.className = 'muted';
      sp.textContent = lbl + ': ';
      const cd = document.createElement('code');
      cd.textContent = val;
      sp.appendChild(cd);
      const b = document.createElement('button');
      b.type = 'button'; b.className = 'sec xs'; b.textContent = DAUI.t('copy');
      b.onclick = () => DAUI.copyText(val, b);
      row.append(sp, b);
      urlBox.appendChild(row);
    });
  },

  async saveDiscordCfg() {
    const msg = document.getElementById('dcMsg');
    const body = {
      rule_a_enabled: document.getElementById('dcRuleA').checked,
      rule_b_enabled: document.getElementById('dcRuleB').checked,
      client_id: document.getElementById('dcClientId').value.trim(),
      oauth_scope: document.getElementById('dcScope').value.trim(),
      keepalive_interval_sec: parseInt(document.getElementById('dcInterval').value, 10) || 120,
    };
    const sec = document.getElementById('dcClientSecret').value.trim();
    if (sec !== '') body.client_secret = sec;
    const { ok, data } = await DAUI.api('/api/admin/discord-config', { method: 'PUT', json: body });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('save_failed'), true);
    DAUI.showMsg(msg, DAUI.t('msg_saved'));
    await this.loadDiscordCfg();
    await this.loadStats();
  },

  /* ================= Tab 4: Other Settings ================= */
  async loadRootCfg() {
    const { ok, data } = await DAUI.api('/api/admin/root-config');
    if (!ok) return;
    document.getElementById('cfgPath').textContent = data.path || '';
    document.getElementById('cfgText').value = data.content || '';
    document.getElementById('rollbackBtn').classList.toggle('hidden', !data.has_backup);
    document.getElementById('bakBadge').classList.toggle('hidden', !data.has_backup);
  },

  async saveRootCfg() {
    const msg = document.getElementById('cfgMsg');
    const { ok, data } = await DAUI.api('/api/admin/root-config', {
      method: 'PUT', json: { content: document.getElementById('cfgText').value },
    });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('save_failed'), true);
    DAUI.showMsg(msg, `${DAUI.t('msg_saved')} (admin_path=${data.admin_path})`);
    await this.loadRootCfg();
    await this.loadStats();
    if (data.admin_path && location.pathname !== data.admin_path && location.pathname !== data.admin_path + '/') {
      const go = await DAUI.confirm(DAUI.t('adm_rootcfg_title'), `${DAUI.t('adm_path_changed')}${data.admin_path}`, { btnClass: 'ok' });
      if (go) location.href = data.admin_path;
    }
  },

  async rollbackRootCfg() {
    const yes = await DAUI.confirm(DAUI.t('adm_btn_rollback'), DAUI.t('adm_rollback_confirm'), { btnClass: 'danger' });
    if (!yes) return;
    const msg = document.getElementById('cfgMsg');
    const { ok, data } = await DAUI.api('/api/admin/root-config/rollback', { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('save_failed'), true);
    DAUI.showMsg(msg, DAUI.t('adm_rollback_ok'));
    await this.loadRootCfg();
    await this.loadStats();
  },

  async loadPortal() {
    const { ok, data } = await DAUI.api('/api/admin/portal');
    if (!ok) return;
    document.getElementById('portalPath').textContent = data.path || '';
    document.getElementById('portalText').value = data.content || '';
  },

  async savePortal() {
    const msg = document.getElementById('portalMsg');
    const { ok, data } = await DAUI.api('/api/admin/portal', {
      method: 'PUT', json: { content: document.getElementById('portalText').value },
    });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('save_failed'), true);
    DAUI.showMsg(msg, DAUI.t('msg_saved'));
  },

  previewPortalModal() {
    const html = document.getElementById('portalText').value;
    const iframe = document.createElement('iframe');
    iframe.setAttribute('sandbox', '');
    iframe.style.cssText = 'width:100%;height:300px;border:1px solid #334155;border-radius:8px;background:#fff';
    iframe.srcdoc = html;
    DAUI.openModal(DAUI.t('adm_btn_sandbox_preview'), iframe);
  },

  async resetPortal() {
    const yes = await DAUI.confirm(DAUI.t('adm_btn_reset_portal'), DAUI.t('adm_portal_reset_confirm'), { btnClass: 'danger' });
    if (!yes) return;
    const msg = document.getElementById('portalMsg');
    const { ok, data } = await DAUI.api('/api/admin/portal/reset', { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('save_failed'), true);
    document.getElementById('portalText').value = data.content || '';
    DAUI.showMsg(msg, DAUI.t('adm_portal_reset_ok'));
  },

  async load2FAStatus() {
    const { ok, data } = await DAUI.api('/api/admin/2fa/status');
    if (!ok) return;
    const on = !!data.totp_enabled;
    const b = document.getElementById('totpStateBadge');
    b.textContent = on ? DAUI.t('enabled') : DAUI.t('disabled');
    b.className = on ? 'badge ok' : 'badge warn';
    document.getElementById('totpEnableArea').classList.toggle('hidden', on);
    document.getElementById('totpDisableArea').classList.toggle('hidden', !on);
  },

  async setup2FA() {
    const msg = document.getElementById('totpMsg');
    const { ok, data } = await DAUI.api('/api/admin/2fa/setup', { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    document.getElementById('totpSecretVal').textContent = data.secret;
    document.getElementById('totpUriVal').textContent = data.otpauth_uri;
    const qrBox = document.getElementById('admQrMount');
    const svg = window.DAUIQR ? window.DAUIQR.generateSVG(data.otpauth_uri, 168) : '';
    qrBox.innerHTML = svg || `<span class="muted">${DAUI.esc(DAUI.t('qr_fallback_hint'))}</span>`;
    document.getElementById('totpSetupBox').classList.remove('hidden');
  },

  async verify2FA() {
    const msg = document.getElementById('totpMsg');
    const code = document.getElementById('totpVerifyCode').value.trim();
    const { ok, data } = await DAUI.api('/api/admin/2fa/verify', { method: 'POST', json: { code } });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('adm_2fa_enabled_ok'));
    document.getElementById('totpSetupBox').classList.add('hidden');
    document.getElementById('totpVerifyCode').value = '';
    await this.load2FAStatus();
    await this.loadStats();
    await this.loadAuditLogs();
  },

  async disable2FA() {
    const msg = document.getElementById('totpMsg');
    const { ok, data } = await DAUI.api('/api/admin/2fa/disable', {
      method: 'POST',
      json: {
        password: document.getElementById('dis2faPass').value,
        code: document.getElementById('dis2faCode').value.trim(),
      },
    });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('adm_2fa_disabled_ok'));
    document.getElementById('dis2faPass').value = '';
    document.getElementById('dis2faCode').value = '';
    await this.load2FAStatus();
    await this.loadStats();
    await this.loadAuditLogs();
  },

  async loadAuditLogs() {
    const { ok, data } = await DAUI.api('/api/admin/audit-logs?limit=100');
    if (!ok) return;
    const tbody = document.getElementById('auditRows');
    tbody.innerHTML = '';
    (data.logs || []).forEach(l => {
      const tr = document.createElement('tr');
      tr.innerHTML = `
        <td><code>${DAUI.esc(l.created_at)}</code></td>
        <td>${DAUI.esc(l.actor_username)}</td>
        <td><span class="badge">${DAUI.esc(l.action)}</span></td>
        <td>${DAUI.esc(l.target)}</td>
        <td class="muted">${DAUI.esc(l.detail)}</td>
        <td><code>${DAUI.esc(l.ip)}</code></td>`;
      tbody.appendChild(tr);
    });
  },
};

AdminApp.init();
