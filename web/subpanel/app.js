// SPDX-License-Identifier: AGPL-3.0-or-later
const DEFAULT_AVATAR_SVG = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 120"><rect width="120" height="120" fill="#5865F2"/><circle cx="44" cy="58" r="9" fill="#fff"/><circle cx="76" cy="58" r="9" fill="#fff"/><path d="M36 82c14 8 34 8 48 0" stroke="#fff" stroke-width="6" fill="none" stroke-linecap="round"/></svg>'
);
const DEFAULT_ART_SVG = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#1e293b"/><stop offset="100%" stop-color="#3b82f6"/></linearGradient></defs><rect width="128" height="128" fill="url(#g)"/><text x="64" y="74" text-anchor="middle" fill="#fff" font-family="monospace" font-size="34" font-weight="900">DA</text></svg>'
);
const PS_ICON_SVG = '<svg viewBox="0 0 24 24" width="14" height="14" fill="currentColor" style="vertical-align:-2px;margin-left:4px"><path d="M9.5 4.2v14.1l2.8.9V7.5c0-.6.3-.9.7-.8.5.1.7.6.7 1.3v4.4c2.4 1.1 4.3.1 4.3-2.9 0-2.6-1.1-4.1-3.9-5l-4.6-1.3zm-1 10.6-4.7 1.7c-1.5.5-2.3 1.4-1.8 2.2.5.8 2 .9 3.7.3l2.8-1v-3.2zm6.1.3-1.3.5v2.9l5.3-1.9c1.5-.5 2.2-1.4 1.7-2.2-.5-.8-2-.9-3.7-.3l-2 1z"/></svg>';
const XBOX_ICON_SVG = '<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" style="vertical-align:-2px;margin-left:4px"><circle cx="12" cy="12" r="9"/><path d="M6.8 6.8c3.2 2.1 6.7 5.6 10.4 10.4M17.2 6.8C14 8.9 10.5 12.4 6.8 17.2"/></svg>';
const GAMEPAD_ICON_SVG = '<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" style="vertical-align:-2px"><rect x="2" y="6" width="20" height="12" rx="4"/><path d="M6 12h4M8 10v4"/><circle cx="15.5" cy="11" r="1" fill="currentColor"/><circle cx="17.5" cy="13" r="1" fill="currentColor"/></svg>';

const SubApp = {
  slug: '',
  overview: null,
  currentSlot: 1,
  isDirty: false,
  imgVer: Date.now(),
  whEnabled: false,
  mode: DAUI.defaultViewMode('daui_sub_mode'),
  desktopTab: 'presets',
  mobileTab: 'preview',
  perspective: 'friend',
  previewTheme: 'dark',
  previewStatus: 'online',
  previewErrors: [],
  previewDebounce: null,
  tickHandle: null,

  qSlug() {
    return '?slug=' + encodeURIComponent(this.slug);
  },

  async init() {
    const m = location.pathname.match(/^\/u\/([^/]+)/);
    this.slug = m ? decodeURIComponent(m[1]) : '';
    document.getElementById('slugBadge').textContent = this.slug;

    try {
      const th = localStorage.getItem('daui_pv_theme');
      if (['dark', 'onyx', 'light'].includes(th)) this.previewTheme = th;
      const st = localStorage.getItem('daui_pv_status');
      if (['online', 'idle', 'dnd', 'invisible'].includes(st)) this.previewStatus = st;
    } catch (_) {}
    document.querySelectorAll('.pv-theme-sel').forEach(s => { s.value = this.previewTheme; });
    document.querySelectorAll('.pv-status-sel').forEach(s => { s.value = this.previewStatus; });

    await DAUI.initI18n('langMount', () => {
      this.applyModeClass();
      if (this.overview) {
        this.renderGlobalHeader();
        this.renderCurrentSlotMeta();
        this.renderPreview();
        this.renderAccountSection();
        if (this.isTabVisible('images')) this.loadImages();
        if (this.isTabVisible('schedules')) this.loadSchedules();
        if (this.isTabVisible('webhook')) this.loadWebhook();
      }
    });

    this.applyModeClass();

    const formRoot = document.getElementById('presetFormRoot');
    formRoot.addEventListener('input', e => {
      if (e.target && e.target.id && e.target.id.startsWith('f')) {
        this.isDirty = true;
        this.updateDirtyHint();
      }
    });
    formRoot.addEventListener('change', e => {
      if (e.target && e.target.id && e.target.id.startsWith('f')) {
        this.isDirty = true;
        this.updateDirtyHint();
      }
    });

    await this.loadOverview();
    this.tickHandle = setInterval(() => this.tickTimers(), 1000);
  },

  isTabVisible(name) {
    if (this.mode === 'desktop') return this.desktopTab === name;
    if (name === 'schedules' || name === 'webhook') return this.mobileTab === 'auto';
    return this.mobileTab === name;
  },

  applyModeClass() {
    const shell = document.getElementById('appShell');
    shell.classList.toggle('mode-desktop', this.mode === 'desktop');
    shell.classList.toggle('mode-mobile', this.mode === 'mobile');
    const btn = document.getElementById('modeBtn');
    if (btn) {
      btn.textContent = this.mode === 'desktop' ? DAUI.t('to_mobile', '📱 Mobile') : DAUI.t('to_desktop', '🖥️ Desktop');
    }
    this.updateSectionVisibility();
  },

  toggleMode() {
    this.mode = this.mode === 'desktop' ? 'mobile' : 'desktop';
    try { localStorage.setItem('daui_sub_mode', this.mode); } catch (_) {}
    this.applyModeClass();
    this.renderPreview();
    DAUI.toast(this.mode === 'mobile' ? DAUI.t('mode_switched_mobile') : DAUI.t('mode_switched_desktop'), 'ok', 2000);
  },

  setDesktopTab(tab) {
    this.desktopTab = tab;
    document.querySelectorAll('.nav-tab').forEach(b => b.classList.toggle('active', b.dataset.dtab === tab));
    this.updateSectionVisibility();
    if (tab === 'images') this.loadImages();
    if (tab === 'schedules') this.loadSchedules();
    if (tab === 'webhook') this.loadWebhook();
    if (tab === 'account') this.renderAccountSection();
  },

  setMobileTab(tab) {
    this.mobileTab = tab;
    document.querySelectorAll('.bnav-btn').forEach(b => b.classList.toggle('active', b.dataset.mtab === tab));
    this.updateSectionVisibility();
    if (tab === 'preview' && this.overview) this.renderPreview();
    if (tab === 'images') this.loadImages();
    if (tab === 'auto') { this.loadSchedules(); this.loadWebhook(); }
    if (tab === 'account') this.renderAccountSection();
  },

  updateSectionVisibility() {
    const isMob = this.mode === 'mobile';
    const secPresets = document.getElementById('sec-presets');
    const secImages = document.getElementById('sec-images');
    const secAuto = document.getElementById('sec-auto');
    const secAccount = document.getElementById('sec-account');
    const mobPv = document.getElementById('mobilePreviewBlock');
    const dcCard = document.getElementById('dcBindCard');
    const remCard = document.getElementById('remoteControlsCard');
    const editor = document.getElementById('presetFormRoot');
    const deskCol = document.getElementById('desktopPreviewCol');
    const cSch = document.getElementById('cardSchedules');
    const cWh = document.getElementById('cardWebhook');

    if (isMob) {
      const mt = this.mobileTab;
      secPresets.classList.toggle('hidden', mt !== 'preview' && mt !== 'edit');
      secImages.classList.toggle('hidden', mt !== 'images');
      secAuto.classList.toggle('hidden', mt !== 'auto');
      secAccount.classList.toggle('hidden', mt !== 'account');

      mobPv.classList.toggle('hidden', mt !== 'preview');
      dcCard.classList.toggle('hidden', mt !== 'preview');
      remCard.classList.toggle('hidden', mt !== 'preview');
      editor.classList.toggle('hidden', mt !== 'edit');
      deskCol.classList.add('hidden');
      cSch.classList.remove('hidden');
      cWh.classList.remove('hidden');
    } else {
      const dt = this.desktopTab;
      secPresets.classList.toggle('hidden', dt !== 'presets');
      secImages.classList.toggle('hidden', dt !== 'images');
      secAuto.classList.toggle('hidden', dt !== 'schedules' && dt !== 'webhook');
      secAccount.classList.toggle('hidden', dt !== 'account');

      mobPv.classList.add('hidden');
      dcCard.classList.remove('hidden');
      remCard.classList.remove('hidden');
      editor.classList.remove('hidden');
      deskCol.classList.remove('hidden');
      cSch.classList.toggle('hidden', dt !== 'schedules');
      cWh.classList.toggle('hidden', dt !== 'webhook');
    }
  },

  toggleAcc(btn) {
    if (this.mode === 'desktop') return;
    btn.closest('.acc-item').classList.toggle('open');
  },

  updateDirtyHint() {
    const el = document.getElementById('dirtyHint');
    if (!el) return;
    el.textContent = this.isDirty ? DAUI.t('save_dirty') : DAUI.t('save_ready');
    el.style.color = this.isDirty ? '#fcd34d' : '';
  },

  async login() {
    const msg = document.getElementById('loginMsg');
    const payload = {
      username: document.getElementById('uUser').value,
      password: document.getElementById('uPass').value,
      expected_slug: this.slug,
    };
    const totp = document.getElementById('uTotp').value.trim();
    if (totp) payload.totp_code = totp;
    const { ok, data } = await DAUI.api('/api/auth/login', { method: 'POST', json: payload });
    if (!ok) {
      if (data.require_totp) document.getElementById('uTotpWrap').classList.remove('hidden');
      return DAUI.showMsg(msg, data.detail || DAUI.t('login_failed'), true);
    }
    await this.loadOverview();
  },

  async logout() {
    await DAUI.api('/api/auth/logout', { method: 'POST' });
    location.reload();
  },

  getInst() {
    if (!this.overview) return null;
    return this.overview.instances.find(x => x.slot_index === this.currentSlot) || this.overview.instances[0];
  },

  renderGlobalHeader() {
    const data = this.overview;
    if (!data) return;
    const bindBtn = document.getElementById('btnBindDc');
    bindBtn.disabled = !data.rule_a_ready;
    document.querySelectorAll('.btn-refresh-dc').forEach(b => b.classList.toggle('hidden', !data.discord));

    if (data.discord) {
      const d = data.discord;
      const lbl = d.discord_global_name ? `${d.discord_global_name} (@${d.discord_username})` : `@${d.discord_username}`;
      document.getElementById('dcBindStatus').textContent = `${DAUI.t('sub_dc_bound_prefix')}${lbl} (ID: ${d.discord_user_id})`;
      bindBtn.textContent = DAUI.t('btn_rebind_dc');
      document.getElementById('btnUnbindDc').classList.remove('hidden');
    } else {
      document.getElementById('dcBindStatus').textContent = data.rule_a_ready
        ? DAUI.t('sub_dc_unbound_ready')
        : DAUI.t('sub_dc_unbound_disabled');
      bindBtn.textContent = DAUI.t('btn_bind_dc');
      document.getElementById('btnUnbindDc').classList.add('hidden');
    }
    document.getElementById('slotSummaryText').textContent = `${DAUI.t('sub_concurrent_lbl')}${data.active_count} / ${data.max_active_instances}`;
  },

  async loadOverview() {
    const { ok, data } = await DAUI.api('/api/my/overview' + this.qSlug());
    if (!ok) return;
    this.overview = data;
    this.imgVer = Date.now();
    if (data.version) {
      const vb = document.getElementById('verBadge');
      if (vb) vb.textContent = data.version;
      const fv = document.getElementById('footerVer');
      if (fv) fv.textContent = data.version;
    }

    document.getElementById('loginBox').classList.add('hidden');
    document.getElementById('panelBox').classList.remove('hidden');
    document.getElementById('logoutBtn').classList.remove('hidden');
    document.getElementById('modeBtn').classList.remove('hidden');

    const qp = new URLSearchParams(location.search);
    const banner = document.getElementById('topBanner');
    if (qp.get('bound') === '1') DAUI.showMsg(banner, DAUI.t('sub_bound_banner'));
    else if (qp.get('err')) DAUI.showMsg(banner, qp.get('err'), true);

    document.getElementById('ownerText').textContent = data.username;
    document.getElementById('pubLinkText').textContent = data.public_link;
    document.getElementById('copyPubBtn').onclick = function () { DAUI.copyText(data.public_link, this); };
    document.getElementById('copySubBtn').onclick = function () { DAUI.copyText(data.subpanel_url, this); };

    const ab = document.getElementById('activeBadge');
    ab.textContent = `${data.active_count}/${data.max_active_instances} LIVE`;
    ab.classList.toggle('hidden', data.active_count === 0);
    document.getElementById('btnStopAll').classList.toggle('hidden', data.active_count === 0);

    this.renderGlobalHeader();
    this.renderSlotTabs();
    this.renderCurrentSlot();
    this.renderAccountSection();
    this.updateSectionVisibility();
  },

  renderSlotTabs() {
    const box = document.getElementById('slotTabs');
    box.innerHTML = '';
    this.overview.instances.forEach(inst => {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'slot-pill' + (inst.slot_index === this.currentSlot ? ' active' : '');
      const left = document.createElement('span');
      left.style.cssText = 'overflow:hidden;text-overflow:ellipsis;white-space:nowrap';
      left.textContent = `#${inst.slot_index} ${inst.profile_name}`;
      const dot = document.createElement('span');
      dot.className = 'dot' + (inst.keepalive_active ? ' live' : '');
      btn.append(left, dot);
      btn.onclick = async () => {
        if (inst.slot_index === this.currentSlot) return;
        if (this.isDirty) {
          const ok = await DAUI.confirm(DAUI.t('confirm'), DAUI.t('dirty_confirm'), { btnClass: 'warn' });
          if (!ok) return;
        }
        this.currentSlot = inst.slot_index;
        ['dcActionMsg', 'saveMsg', 'pngMsg'].forEach(id => DAUI.showMsg(document.getElementById(id), ''));
        this.renderSlotTabs();
        this.renderCurrentSlot();
      };
      box.appendChild(btn);
    });
  },

  renderCurrentSlotMeta() {
    const inst = this.getInst();
    if (!inst) return;
    const isLive = !!inst.keepalive_active;
    const canPush = !!(this.overview.rule_a_ready && this.overview.discord);

    const slotPrefix = `${DAUI.t('sub_slot_prefix')}${inst.slot_index}`;
    const slotHeading = (inst.profile_name && inst.profile_name !== slotPrefix)
      ? `${slotPrefix}: ${inst.profile_name}`
      : slotPrefix;
    document.getElementById('curSlotHeading').textContent = slotHeading;
    document.getElementById('curSlotLiveBadge').classList.toggle('hidden', !isLive);
    document.getElementById('curSlotManualBadge').classList.toggle('hidden', !inst.manual_mode);

    let info = isLive ? 'LIVE' : DAUI.t('sub_status_stopped');
    if (inst.last_push_at) info += ` | ${DAUI.t('sub_last_push')}${inst.last_push_at}`;
    document.getElementById('curSlotPushInfo').textContent = info;

    const errBox = document.getElementById('slotLastErrBox');
    if (inst.last_error) {
      errBox.textContent = `${DAUI.t('sub_last_err')}${inst.last_error}`;
      errBox.classList.remove('hidden');
    } else {
      errBox.textContent = '';
      errBox.classList.add('hidden');
    }

    document.getElementById('btnStartPush').classList.toggle('hidden', !canPush || isLive);
    document.getElementById('btnSyncPush').classList.toggle('hidden', !canPush || !isLive);
    document.getElementById('btnRecreatePush').classList.toggle('hidden', !canPush || !isLive);
    document.getElementById('btnStopPush').classList.toggle('hidden', !isLive);
  },

  renderCurrentSlot() {
    const inst = this.getInst();
    if (!inst) return;
    this.renderCurrentSlotMeta();

    document.getElementById('fProfileName').value = inst.profile_name || '';
    document.getElementById('fTitle').value = inst.display_title || '';
    document.getElementById('fType').value = String(inst.activity_type || 0);
    document.getElementById('fPlatform').value = inst.platform || 'desktop';
    document.getElementById('fDisplayType').value = String(inst.status_display_type || 0);
    document.getElementById('fTimerMode').value = inst.timer_mode || 'elapsed';
    document.getElementById('fCustomStart').value = DAUI.epochToLocalInput(inst.custom_start_epoch);
    document.getElementById('fCountdownEnd').value = DAUI.epochToLocalInput(inst.countdown_end_epoch);
    document.getElementById('fPartySize').value = inst.party_size || 0;
    document.getElementById('fPartyMax').value = inst.party_max || 0;
    document.getElementById('fEnabled').checked = !!inst.is_enabled;

    document.getElementById('fDetails').value = inst.details || '';
    document.getElementById('fDetailsUrl').value = inst.details_url || '';
    document.getElementById('fState').value = inst.state || '';
    document.getElementById('fStateUrl').value = inst.state_url || '';

    document.getElementById('fBtn1Label').value = inst.button1_label || '';
    document.getElementById('fBtn1Url').value = inst.button1_url || '';
    document.getElementById('fBtn2Label').value = inst.button2_label || '';
    document.getElementById('fBtn2Url').value = inst.button2_url || '';

    document.getElementById('fLargeImg').value = inst.large_image || '';
    document.getElementById('fLargeText').value = inst.large_text || '';
    document.getElementById('fLargeUrl').value = inst.large_url || '';
    document.getElementById('fSmallImg').value = inst.small_image || '';
    document.getElementById('fSmallText').value = inst.small_text || '';
    document.getElementById('fSmallUrl').value = inst.small_url || '';

    this.toggleTimerInputs();

    const canManual = !!this.overview.can_manual_json;
    const isAdminViewingLockedUser = (this.overview.viewer_role === 'admin' && this.overview.role !== 'admin' && !canManual);
    document.getElementById('manualLockedHint').classList.toggle('hidden', !isAdminViewingLockedUser);
    document.getElementById('manualJsonCard').classList.toggle('hidden', !canManual);
    if (canManual) {
      document.getElementById('fManualMode').checked = !!inst.manual_mode;
      document.getElementById('fManualJson').value = inst.manual_json || '';
    }

    const canShow = !!this.overview.can_show_json;
    document.getElementById('sourceViewCard').classList.toggle('hidden', !canShow);
    if (canShow) {
      document.getElementById('sourceCodeView').textContent = inst.effective_json || '{}';
    }

    this.isDirty = false;
    this.updateDirtyHint();
    this.renderPreview();
  },

  toggleTimerInputs() {
    const mode = document.getElementById('fTimerMode').value;
    document.getElementById('wrapCustomStart').classList.toggle('hidden', mode !== 'custom_start');
    document.getElementById('wrapCountdownEnd').classList.toggle('hidden', mode !== 'countdown');
  },

  resolvePreviewImg(val, fallback) {
    const v = (val || '').trim();
    if (!v) return fallback || '';
    if (v.startsWith('https://') || v.startsWith('http://')) return v;
    if (/^[a-fA-F0-9]{32}\.png$/.test(v)) return '/assets/png/' + v + '?v=' + this.imgVer;
    return fallback || '';
  },

  setPerspective(mode) {
    this.perspective = mode;
    ['M', 'D'].forEach(suf => {
      document.getElementById('btnPerspSelf' + suf).className = mode === 'self' ? 'xs' : 'sec xs';
      document.getElementById('btnPerspFriend' + suf).className = mode === 'friend' ? 'xs' : 'sec xs';
    });
    this.renderPreview();
  },

  setPreviewTheme(th) {
    this.previewTheme = th;
    try { localStorage.setItem('daui_pv_theme', th); } catch (_) {}
    document.querySelectorAll('.pv-theme-sel').forEach(s => { s.value = th; });
    this.renderPreview();
  },

  setPreviewStatus(st) {
    this.previewStatus = st;
    try { localStorage.setItem('daui_pv_status', st); } catch (_) {}
    document.querySelectorAll('.pv-status-sel').forEach(s => { s.value = st; });
    this.renderPreview();
  },

  /* ================= High-Fidelity Synthesized Discord Card + Error Reporting ================= */
  formatTimerText() {
    const inst = this.getInst();
    if (!inst) return '';
    const tm = document.getElementById('fTimerMode').value;
    if (tm === 'none') return '';
    const fmt = sec => {
      sec = Math.max(0, Math.floor(sec));
      const h = Math.floor(sec / 3600);
      const m = Math.floor((sec % 3600) / 60);
      const s = sec % 60;
      const pad = n => String(n).padStart(2, '0');
      return h > 0 ? `${pad(h)}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
    };
    const nowSec = Math.floor(Date.now() / 1000);
    if (tm === 'countdown') {
      const endEp = DAUI.localInputToEpoch(document.getElementById('fCountdownEnd').value) || inst.countdown_end_epoch || 0;
      if (!endEp || endEp <= nowSec) return DAUI.t('pv_timer_expired');
      return `${fmt(endEp - nowSec)} ${DAUI.t('pv_left_suffix')}`;
    }
    if (tm === 'custom_start') {
      const stEp = DAUI.localInputToEpoch(document.getElementById('fCustomStart').value) || inst.custom_start_epoch || nowSec;
      return `${fmt(Math.max(0, nowSec - stEp))} ${DAUI.t('pv_elapsed_suffix')}`;
    }
    const startSec = inst.session_started_at > 0 ? Math.floor(inst.session_started_at / 1000) : nowSec;
    return `${fmt(Math.max(0, nowSec - startSec))} ${DAUI.t('pv_elapsed_suffix')}`;
  },

  tickTimers() {
    if (!this.overview) return;
    const txt = this.formatTimerText();
    document.querySelectorAll('.dc-timer-val').forEach(el => { el.textContent = txt; });
  },

  addPreviewError(msg) {
    if (!msg || this.previewErrors.includes(msg)) return;
    this.previewErrors.push(msg);
    this.syncPreviewErrorBoxes();
  },

  syncPreviewErrorBoxes() {
    const text = this.previewErrors.join('\n');
    ['mobilePreviewErr', 'desktopPreviewErr'].forEach(id => {
      const el = document.getElementById(id);
      if (!el) return;
      if (text) {
        el.textContent = text;
        el.style.whiteSpace = 'pre-line';
        el.classList.remove('hidden');
      } else {
        el.textContent = '';
        el.classList.add('hidden');
      }
    });
  },

  onCardImgError(imgEl, label, fallbackUrl) {
    if (imgEl.dataset.failed) return;
    imgEl.dataset.failed = '1';
    this.addPreviewError(`${DAUI.t('pv_img_err')}${label}`);
    if (fallbackUrl) {
      imgEl.src = fallbackUrl;
    } else {
      imgEl.classList.add('hidden');
    }
  },

  schedulePreviewUpdate(rebuildMedia = false) {
    if (!this.overview) return;
    if (!rebuildMedia) {
      const activeId = this.mode === 'mobile' ? 'mobileCardMount' : 'desktopCardMount';
      const activeEl = document.getElementById(activeId);
      if (activeEl && activeEl.querySelector('.dc-card')) {
        this.updateCardTextInPlace(activeEl);
        return;
      }
      this.renderPreview();
      return;
    }
    if (this.previewDebounce) clearTimeout(this.previewDebounce);
    this.previewDebounce = setTimeout(() => {
      this.previewDebounce = null;
      this.renderPreview();
    }, 220);
  },

  buildPreviewButtonsHTML() {
    let btnsHTML = '';
    const b1l = document.getElementById('fBtn1Label').value.trim();
    const b1u = document.getElementById('fBtn1Url').value.trim();
    const b2l = document.getElementById('fBtn2Label').value.trim();
    const b2u = document.getElementById('fBtn2Url').value.trim();
    if (b1l && b1u) {
      btnsHTML += `<button type="button" class="dc-act-btn" data-btn-kind="custom" data-btn-label="${DAUI.escAttr(b1l)}" data-btn-url="${DAUI.escAttr(b1u)}">${DAUI.esc(b1l)}</button>`;
    }
    if (b2l && b2u) {
      btnsHTML += `<button type="button" class="dc-act-btn" data-btn-kind="custom" data-btn-label="${DAUI.escAttr(b2l)}" data-btn-url="${DAUI.escAttr(b2u)}">${DAUI.esc(b2l)}</button>`;
    }
    if (this.perspective === 'friend') {
      btnsHTML += `<button type="button" class="dc-act-btn official-link" data-btn-kind="entrypoint">${DAUI.esc(DAUI.t('pv_official_link'))}</button>`;
    }
    return btnsHTML;
  },

  bindButtonEvents(rootEl) {
    if (!rootEl) return;
    rootEl.querySelectorAll('.dc-act-btn').forEach(btn => {
      btn.addEventListener('click', () => {
        if (btn.dataset.btnKind === 'entrypoint') {
          DAUI.toast(DAUI.t('pv_entrypoint_tip'), 'ok');
        } else {
          this.onPreviewBtnClick(btn.dataset.btnLabel || '', btn.dataset.btnUrl || '');
        }
      });
    });
  },

  bindCardEvents(mountEl) {
    if (!mountEl) return;
    this.bindButtonEvents(mountEl);
    mountEl.querySelectorAll('img[data-img-role]').forEach(img => {
      img.addEventListener('error', () => {
        const role = img.dataset.imgRole;
        if (role === 'banner') {
          if (!img.dataset.failed) {
            img.dataset.failed = '1';
            this.addPreviewError(`${DAUI.t('pv_img_err')}Banner`);
          }
        } else if (role === 'avatar') {
          this.onCardImgError(img, 'Discord Avatar', DEFAULT_AVATAR_SVG);
        } else if (role === 'deco') {
          this.onCardImgError(img, 'Avatar Decoration', '');
        } else if (role === 'large') {
          this.onCardImgError(img, 'Large Image', DEFAULT_ART_SVG);
        } else if (role === 'small') {
          this.onCardImgError(img, 'Small Image', '');
        } else if (role === 'mini') {
          if (!img.dataset.failed) {
            img.dataset.failed = '1';
            img.src = DEFAULT_AVATAR_SVG;
          }
        }
      });
    });
  },

  buildActHeaderHTML(typeVal, plat, verb) {
    const p = (plat || 'desktop').toLowerCase();
    const isPS = (p === 'ps5' || p === 'ps4');
    const isXbox = (p === 'xbox');
    if (typeVal === '0' && isPS) {
      return `<span>${DAUI.esc(DAUI.t('pv_playing_on_ps'))}${PS_ICON_SVG}</span><span style="opacity:.65;letter-spacing:2px">•••</span>`;
    }
    if (typeVal === '0' && isXbox) {
      return `<span>${DAUI.esc(DAUI.t('pv_playing_on_xbox'))}${XBOX_ICON_SVG}</span><span style="opacity:.65;letter-spacing:2px">•••</span>`;
    }
    return `<span>${DAUI.esc(verb)}</span><span style="opacity:.85">${DAUI.esc(p.toUpperCase())}</span>`;
  },

  buildTimerIconHTML(typeVal) {
    return typeVal === '0' ? GAMEPAD_ICON_SVG : '⏱';
  },

  updateCardTextInPlace(mountEl) {
    const title = document.getElementById('fTitle').value || '(Untitled)';
    const typeVal = document.getElementById('fType').value;
    const verb = DAUI.t('type_' + typeVal);
    const plat = document.getElementById('fPlatform').value || 'desktop';
    const sdt = parseInt(document.getElementById('fDisplayType').value, 10) || 0;
    const details = document.getElementById('fDetails').value || '';
    const state = document.getElementById('fState').value || '';
    const ps = parseInt(document.getElementById('fPartySize').value, 10) || 0;
    const pm = parseInt(document.getElementById('fPartyMax').value, 10) || 0;
    const stateLine = (ps > 0 && pm >= ps) ? `${state} (${ps} of ${pm})`.trim() : state;
    const lText = document.getElementById('fLargeText').value || '';
    const sText = document.getElementById('fSmallText').value || '';
    const timerText = this.formatTimerText();

    let miniLine = title;
    if (sdt === 1 && stateLine) miniLine = stateLine;
    else if (sdt === 2 && details) miniLine = details;

    const hdrEl = mountEl.querySelector('.dc-act-header');
    if (hdrEl) hdrEl.innerHTML = this.buildActHeaderHTML(typeVal, plat, verb);

    const setTxt = (sel, val) => { const el = mountEl.querySelector(sel); if (el) el.textContent = val; };
    setTxt('.dc-act-name', title);

    const detEl = mountEl.querySelector('.dc-act-details');
    if (detEl) { detEl.textContent = details; detEl.classList.toggle('hidden', !details); }
    const stEl = mountEl.querySelector('.dc-act-state');
    if (stEl) { stEl.textContent = stateLine; stEl.classList.toggle('hidden', !stateLine); }

    const timerWrap = mountEl.querySelector('.dc-act-timer');
    if (timerWrap) {
      const ti = timerWrap.querySelector('.dc-timer-icon');
      if (ti) ti.innerHTML = this.buildTimerIconHTML(typeVal);
      const tv = timerWrap.querySelector('.dc-timer-val');
      if (tv) tv.textContent = timerText;
      timerWrap.classList.toggle('hidden', !timerText);
    }

    const lgImg = mountEl.querySelector('.dc-art-large');
    if (lgImg) lgImg.title = lText;
    const smImg = mountEl.querySelector('.dc-art-small');
    if (smImg) smImg.title = sText;

    const btnsBox = mountEl.querySelector('.dc-act-buttons');
    if (btnsBox) {
      const btnsHTML = this.buildPreviewButtonsHTML();
      btnsBox.innerHTML = btnsHTML;
      btnsBox.classList.toggle('hidden', !btnsHTML);
      this.bindButtonEvents(btnsBox);
    }

    setTxt('.dc-member-sdt', String(sdt));
    setTxt('.dc-mini-verb', verb);
    setTxt('.dc-mini-line', miniLine);
  },

  renderPreview() {
    if (this.previewDebounce) {
      clearTimeout(this.previewDebounce);
      this.previewDebounce = null;
    }
    const inst = this.getInst();
    if (!inst || !this.overview) return;

    this.previewErrors = [];
    const dc = this.overview.discord;
    if (!dc) {
      this.previewErrors.push(DAUI.t('pv_unbound_warn'));
    } else if (dc.last_error) {
      this.previewErrors.push(`Discord: ${dc.last_error}`);
    }
    if (inst.last_error) {
      this.previewErrors.push(`Slot #${inst.slot_index}: ${inst.last_error}`);
    }

    const activeId = this.mode === 'mobile' ? 'mobileCardMount' : 'desktopCardMount';
    const otherId = this.mode === 'mobile' ? 'desktopCardMount' : 'mobileCardMount';
    const activeEl = document.getElementById(activeId);
    const otherEl = document.getElementById(otherId);
    if (otherEl) otherEl.innerHTML = '';

    if (activeEl) {
      activeEl.innerHTML = this.buildDiscordCardHTML(dc, inst);
      this.bindCardEvents(activeEl);
    }
    this.syncPreviewErrorBoxes();
  },

  buildDiscordCardHTML(dc, inst) {
    const uid = dc ? dc.discord_user_id : '';
    const uname = dc ? (dc.discord_username || this.overview.username) : this.overview.username;
    const gname = dc ? (dc.discord_global_name || uname) : uname;

    // Avatar URL from real Discord CDN (fallback to inline SVG)
    let avatarUrl = DEFAULT_AVATAR_SVG;
    if (dc && dc.discord_avatar && uid) {
      const ext = dc.discord_avatar.startsWith('a_') ? 'gif' : 'png';
      avatarUrl = `https://cdn.discordapp.com/avatars/${encodeURIComponent(uid)}/${encodeURIComponent(dc.discord_avatar)}.${ext}?size=128`;
    }

    // Banner / Accent Color
    const accentHex = (dc && dc.discord_accent_color > 0)
      ? '#' + dc.discord_accent_color.toString(16).padStart(6, '0')
      : '#5865F2';
    let bannerStyle = `background-color:${accentHex}`;
    let bannerProbe = '';
    if (dc && dc.discord_banner && uid) {
      const bext = dc.discord_banner.startsWith('a_') ? 'gif' : 'png';
      const bUrl = `https://cdn.discordapp.com/banners/${encodeURIComponent(uid)}/${encodeURIComponent(dc.discord_banner)}.${bext}?size=480`;
      const safeBUrl = DAUI.escAttr(bUrl);
      bannerStyle = `background-image:url('${safeBUrl}');background-color:${accentHex}`;
      bannerProbe = `<img src="${safeBUrl}" alt="" class="hidden" data-img-role="banner">`;
    }

    // Avatar Decoration
    let decoHtml = '';
    if (dc && dc.discord_deco_asset) {
      const decoUrl = `https://cdn.discordapp.com/avatar-decoration-presets/${encodeURIComponent(dc.discord_deco_asset)}.png`;
      decoHtml = `<img class="dc-deco-img" src="${DAUI.escAttr(decoUrl)}" alt="" data-img-role="deco">`;
    }

    // Public Flags Official Badges
    const flags = dc ? (dc.discord_public_flags || 0) : 0;
    let badgesHTML = '';
    if (flags & (1 << 22)) badgesHTML += `<span class="dc-badge-icon" title="Active Developer"><svg viewBox="0 0 24 24" width="15" height="15" fill="#23a55a"><path d="M12 2L3 7v10l9 5 9-5V7l-9-5zm-1 13l-4-4 1.4-1.4L11 12.2l5.6-5.6L18 8l-7 7z"/></svg></span>`;
    if (flags & (1 << 6)) badgesHTML += `<span class="dc-badge-icon" title="HypeSquad Bravery"><svg viewBox="0 0 24 24" width="15" height="15" fill="#9c84ef"><polygon points="12,2 22,12 12,22 2,12"/></svg></span>`;
    if (flags & (1 << 7)) badgesHTML += `<span class="dc-badge-icon" title="HypeSquad Brilliance"><svg viewBox="0 0 24 24" width="15" height="15" fill="#f47b67"><polygon points="12,2 22,12 12,22 2,12"/></svg></span>`;
    if (flags & (1 << 8)) badgesHTML += `<span class="dc-badge-icon" title="HypeSquad Balance"><svg viewBox="0 0 24 24" width="15" height="15" fill="#45ddc0"><polygon points="12,2 22,12 12,22 2,12"/></svg></span>`;
    if (flags & (1 << 9)) badgesHTML += `<span class="dc-badge-icon" title="Early Supporter"><svg viewBox="0 0 24 24" width="15" height="15" fill="#f0b232"><path d="M12 3l2.8 5.7 6.2.9-4.5 4.4 1.1 6.2L12 17.3 6.4 20.2l1.1-6.2L3 9.6l6.2-.9z"/></svg></span>`;
    if (flags & (1 << 3)) badgesHTML += `<span class="dc-badge-icon" title="Bug Hunter"><svg viewBox="0 0 24 24" width="15" height="15" fill="#38bdf8"><circle cx="12" cy="13" r="6"/><path d="M9 5l3 3 3-3" stroke="#38bdf8" stroke-width="2" fill="none"/></svg></span>`;

    const clanHTML = (dc && dc.discord_clan_tag)
      ? `<span class="dc-clan-tag">⚡ ${DAUI.esc(dc.discord_clan_tag)}</span>` : '';

    // Form fields live preview
    const title = document.getElementById('fTitle').value || '(Untitled)';
    const typeVal = document.getElementById('fType').value;
    const verb = DAUI.t('type_' + typeVal);
    const plat = document.getElementById('fPlatform').value || 'desktop';
    const sdt = parseInt(document.getElementById('fDisplayType').value, 10) || 0;
    const details = document.getElementById('fDetails').value || '';
    const state = document.getElementById('fState').value || '';
    const ps = parseInt(document.getElementById('fPartySize').value, 10) || 0;
    const pm = parseInt(document.getElementById('fPartyMax').value, 10) || 0;
    const stateLine = (ps > 0 && pm >= ps) ? `${state} (${ps} of ${pm})`.trim() : state;

    const lUrl = this.resolvePreviewImg(document.getElementById('fLargeImg').value, this.overview.default_png_url || DEFAULT_ART_SVG);
    const sUrl = this.resolvePreviewImg(document.getElementById('fSmallImg').value, '');
    const lText = document.getElementById('fLargeText').value || '';
    const sText = document.getElementById('fSmallText').value || '';

    const timerText = this.formatTimerText();
    const btnsHTML = this.buildPreviewButtonsHTML();

    let miniLine = title;
    if (sdt === 1 && stateLine) miniLine = stateLine;
    else if (sdt === 2 && details) miniLine = details;

    const safeAvatarUrl = DAUI.escAttr(avatarUrl);
    const safeLargeUrl = DAUI.escAttr(lUrl);
    const safeSmallUrl = DAUI.escAttr(sUrl);

    return `
      <div class="dc-card dc-theme-${DAUI.escAttr(this.previewTheme)}">
        <div class="dc-banner" style="${bannerStyle}">${bannerProbe}</div>
        <div class="dc-avatar-row">
          <div class="dc-avatar-wrap">
            <img class="dc-avatar-img" src="${safeAvatarUrl}" alt="avatar" data-img-role="avatar">
            ${decoHtml}
            <span class="dc-status-dot st-${DAUI.escAttr(this.previewStatus)}"></span>
          </div>
          ${badgesHTML ? `<div class="dc-badges-row">${badgesHTML}</div>` : ''}
        </div>
        <div class="dc-identity">
          <div class="dc-global-name">${DAUI.esc(gname)} ${clanHTML}</div>
          <div class="dc-username">@${DAUI.esc(uname)}</div>
        </div>
        <div class="dc-divider"></div>
        <div class="dc-activity">
          <div class="dc-act-header">
            ${this.buildActHeaderHTML(typeVal, plat, verb)}
          </div>
          <div class="dc-act-body">
            <div class="dc-art-wrap">
              <img class="dc-art-large" src="${safeLargeUrl}" title="${DAUI.escAttr(lText)}" alt="large" data-img-role="large">
              ${sUrl ? `<img class="dc-art-small" src="${safeSmallUrl}" title="${DAUI.escAttr(sText)}" alt="small" data-img-role="small">` : ''}
            </div>
            <div class="dc-act-info">
              <div class="dc-act-name">${DAUI.esc(title)}</div>
              <div class="dc-act-line dc-act-details${details ? '' : ' hidden'}">${DAUI.esc(details)}</div>
              <div class="dc-act-line dc-act-state${stateLine ? '' : ' hidden'}">${DAUI.esc(stateLine)}</div>
              <div class="dc-act-timer${timerText ? '' : ' hidden'}"><span class="dc-timer-icon">${this.buildTimerIconHTML(typeVal)}</span><span class="dc-timer-val">${DAUI.esc(timerText)}</span></div>
            </div>
          </div>
          <div class="dc-act-buttons${btnsHTML ? '' : ' hidden'}">${btnsHTML}</div>
        </div>
      </div>

      <div class="muted mt-2" style="font-size:11.5px">${DAUI.esc(DAUI.t('pv_member_lbl'))} (status_display_type = <span class="dc-member-sdt">${sdt}</span>)</div>
      <div class="dc-member-mini dc-theme-${DAUI.escAttr(this.previewTheme)}">
        <div class="dc-mini-ava-wrap">
          <img class="dc-mini-ava" src="${safeAvatarUrl}" alt="mini" data-img-role="mini">
          <span class="dc-mini-dot st-${DAUI.escAttr(this.previewStatus)}"></span>
        </div>
        <div style="min-width:0;flex:1">
          <div class="dc-mini-name">${DAUI.esc(gname)}</div>
          <div class="dc-mini-sub"><span class="dc-mini-verb">${DAUI.esc(verb)}</span> <strong class="dc-mini-line">${DAUI.esc(miniLine)}</strong></div>
        </div>
      </div>`;
  },

  onPreviewBtnClick(label, url) {
    if (this.perspective === 'self') {
      DAUI.toast(`${DAUI.t('pv_self_btn_warn')} (${label})`, 'warn');
    } else {
      DAUI.toast(`${label} → ${url}`, 'ok');
    }
  },

  /* ================= Preset Save & Push Controls ================= */
  resolveTemplateImgUrl(val) {
    const v = (val || '').trim();
    if (!v) return '';
    if (v.startsWith('https://') || v.startsWith('http://')) return v;
    if (/^[a-fA-F0-9]{32}\.png$/.test(v)) {
      const dom = (this.overview && this.overview.domain) || location.host;
      return `https://${dom}/assets/png/${v}`;
    }
    return '';
  },

  fillManualTemplate() {
    const tpl = {
      name: document.getElementById('fTitle').value.trim() || 'DA-UI Activity',
      type: parseInt(document.getElementById('fType').value, 10) || 0,
      platform: document.getElementById('fPlatform').value || 'desktop',
    };
    const sdt = parseInt(document.getElementById('fDisplayType').value, 10) || 0;
    if (sdt !== 0) tpl.status_display_type = sdt;

    const details = document.getElementById('fDetails').value.trim();
    const detailsUrl = document.getElementById('fDetailsUrl').value.trim();
    if (details) {
      tpl.details = details;
      if (detailsUrl) tpl.details_url = detailsUrl;
    }

    const state = document.getElementById('fState').value.trim();
    const stateUrl = document.getElementById('fStateUrl').value.trim();
    if (state) {
      tpl.state = state;
      if (stateUrl) tpl.state_url = stateUrl;
    }

    const tm = document.getElementById('fTimerMode').value;
    const nowSec = Math.floor(Date.now() / 1000);
    if (tm === 'elapsed') {
      tpl.timestamps = { start: nowSec * 1000 };
    } else if (tm === 'custom_start') {
      const stEp = DAUI.localInputToEpoch(document.getElementById('fCustomStart').value);
      if (stEp > 0) tpl.timestamps = { start: stEp * 1000 };
    } else if (tm === 'countdown') {
      const endEp = DAUI.localInputToEpoch(document.getElementById('fCountdownEnd').value);
      if (endEp > nowSec) tpl.timestamps = { start: nowSec * 1000, end: endEp * 1000 };
    }

    const ps = parseInt(document.getElementById('fPartySize').value, 10) || 0;
    const pm = parseInt(document.getElementById('fPartyMax').value, 10) || 0;
    if (ps > 0 && pm >= ps) {
      tpl.party = { id: `daui-slot-${this.currentSlot}`, size: [ps, pm] };
    }

    const assets = {};
    const lUrl = this.resolveTemplateImgUrl(document.getElementById('fLargeImg').value);
    const lText = document.getElementById('fLargeText').value.trim();
    const lClickUrl = document.getElementById('fLargeUrl').value.trim();
    if (lUrl) assets.large_image = lUrl;
    if (lText) assets.large_text = lText;
    if (lClickUrl) assets.large_url = lClickUrl;

    const sUrl = this.resolveTemplateImgUrl(document.getElementById('fSmallImg').value);
    const sText = document.getElementById('fSmallText').value.trim();
    const sClickUrl = document.getElementById('fSmallUrl').value.trim();
    if (sUrl) assets.small_image = sUrl;
    if (sText) assets.small_text = sText;
    if (sClickUrl) assets.small_url = sClickUrl;
    if (Object.keys(assets).length > 0) tpl.assets = assets;

    const buttons = [];
    const b1l = document.getElementById('fBtn1Label').value.trim();
    const b1u = document.getElementById('fBtn1Url').value.trim();
    const b2l = document.getElementById('fBtn2Label').value.trim();
    const b2u = document.getElementById('fBtn2Url').value.trim();
    if (b1l && b1u) buttons.push({ label: b1l, url: b1u });
    if (b2l && b2u) buttons.push({ label: b2l, url: b2u });
    if (buttons.length > 0) tpl.buttons = buttons;

    document.getElementById('fManualJson').value = JSON.stringify(tpl, null, 2);
    this.isDirty = true;
    this.updateDirtyHint();
  },

  async saveSlot() {
    const msg = document.getElementById('saveMsg');
    const body = {
      profile_name: document.getElementById('fProfileName').value,
      display_title: document.getElementById('fTitle').value,
      activity_type: parseInt(document.getElementById('fType').value, 10),
      platform: document.getElementById('fPlatform').value,
      status_display_type: parseInt(document.getElementById('fDisplayType').value, 10),
      details: document.getElementById('fDetails').value,
      details_url: document.getElementById('fDetailsUrl').value,
      state: document.getElementById('fState').value,
      state_url: document.getElementById('fStateUrl').value,
      large_image: document.getElementById('fLargeImg').value.trim(),
      large_text: document.getElementById('fLargeText').value,
      large_url: document.getElementById('fLargeUrl').value,
      small_image: document.getElementById('fSmallImg').value.trim(),
      small_text: document.getElementById('fSmallText').value,
      small_url: document.getElementById('fSmallUrl').value,
      button1_label: document.getElementById('fBtn1Label').value,
      button1_url: document.getElementById('fBtn1Url').value,
      button2_label: document.getElementById('fBtn2Label').value,
      button2_url: document.getElementById('fBtn2Url').value,
      timer_mode: document.getElementById('fTimerMode').value,
      custom_start_epoch: DAUI.localInputToEpoch(document.getElementById('fCustomStart').value),
      countdown_end_epoch: DAUI.localInputToEpoch(document.getElementById('fCountdownEnd').value),
      party_size: parseInt(document.getElementById('fPartySize').value, 10) || 0,
      party_max: parseInt(document.getElementById('fPartyMax').value, 10) || 0,
      is_enabled: document.getElementById('fEnabled').checked,
    };
    if (this.overview && this.overview.can_manual_json) {
      body.manual_mode = document.getElementById('fManualMode').checked;
      body.manual_json = document.getElementById('fManualJson').value;
    }

    const { ok, data } = await DAUI.api(`/api/my/instances/${this.currentSlot}${this.qSlug()}`, {
      method: 'PUT', json: body,
    });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('save_failed'), true);
    this.isDirty = false;
    this.updateDirtyHint();
    DAUI.showMsg(msg, DAUI.t('msg_saved') + (data.sync_note || ''));
    await this.loadOverview();
  },

  bindDiscord() {
    location.href = `/api/discord/authorize?from=subpanel&slug=${encodeURIComponent(this.slug)}`;
  },

  async refreshDiscordProfile() {
    const msg = document.getElementById('dcGlobalMsg');
    const { ok, data } = await DAUI.api('/api/my/discord/refresh-profile' + this.qSlug(), { method: 'POST' });
    if (!ok) {
      const errDetail = data.detail || DAUI.t('action_failed');
      this.addPreviewError(errDetail);
      return DAUI.showMsg(msg, errDetail, true);
    }
    DAUI.showMsg(msg, DAUI.t('msg_dc_profile_refreshed'));
    await this.loadOverview();
  },

  async startSlot() {
    const msg = document.getElementById('dcActionMsg');
    if (this.overview && this.overview.active_count >= 1) {
      const yes = await DAUI.confirm(DAUI.t('btn_start'), DAUI.t('dual_confirm'), { btnClass: 'warn' });
      if (!yes) return;
    }
    const { ok, data } = await DAUI.api(`/api/my/instances/${this.currentSlot}/start${this.qSlug()}`, { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('msg_started') + (data.note || ''));
    await this.loadOverview();
  },

  async syncSlot() {
    const msg = document.getElementById('dcActionMsg');
    const { ok, data } = await DAUI.api(`/api/my/instances/${this.currentSlot}/push${this.qSlug()}`, { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('msg_synced') + (data.note || ''));
    await this.loadOverview();
  },

  async recreateSlot() {
    const msg = document.getElementById('dcActionMsg');
    const { ok, data } = await DAUI.api(`/api/my/instances/${this.currentSlot}/recreate${this.qSlug()}`, { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('msg_recreated') + (data.note || ''));
    await this.loadOverview();
  },

  async stopSlot() {
    const msg = document.getElementById('dcActionMsg');
    const { ok, data } = await DAUI.api(`/api/my/instances/${this.currentSlot}/stop${this.qSlug()}`, { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('msg_stopped'));
    await this.loadOverview();
  },

  async stopAll() {
    const msg = document.getElementById('dcGlobalMsg');
    await DAUI.api('/api/my/presence/stop-all' + this.qSlug(), { method: 'POST' });
    DAUI.showMsg(msg, DAUI.t('msg_stopped_all'));
    await this.loadOverview();
  },

  async unbindDiscord() {
    const yes = await DAUI.confirm(DAUI.t('btn_unbind_dc'), DAUI.t('msg_unbind_confirm'), { btnClass: 'danger' });
    if (!yes) return;
    const msg = document.getElementById('dcGlobalMsg');
    const { ok, data } = await DAUI.api('/api/my/discord/unbind' + this.qSlug(), { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('msg_unbound'));
    await this.loadOverview();
  },

  async uploadSlotImg(kind) {
    const msg = document.getElementById('pngMsg');
    const inp = document.getElementById(kind === 'large' ? 'uLargeFile' : 'uSmallFile');
    const f = inp.files[0];
    if (!f) return DAUI.showMsg(msg, DAUI.t('msg_pick_img'), true);
    const fd = new FormData();
    fd.append('file', f);
    const { ok, data } = await DAUI.api(
      `/api/my/upload/image${this.qSlug()}&slot=${this.currentSlot}&kind=${kind}`,
      { method: 'POST', body: fd }
    );
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('upload_failed'), true);
    inp.value = '';
    if (data.filename) {
      document.getElementById(kind === 'large' ? 'fLargeImg' : 'fSmallImg').value = data.filename;
      const inst = this.getInst();
      if (inst) {
        if (kind === 'large') {
          inst.large_image = data.filename;
          inst.large_image_url = data.url || ('/assets/png/' + data.filename);
        } else {
          inst.small_image = data.filename;
          inst.small_image_url = data.url || ('/assets/png/' + data.filename);
        }
      }
    }
    this.imgVer = Date.now();
    this.renderPreview();
    if (data.manual_mode) {
      DAUI.showMsg(msg, DAUI.t('msg_img_manual') + data.full_url);
    } else {
      DAUI.showMsg(msg, data.synced ? DAUI.t('msg_img_synced') : DAUI.t('msg_img_applied'));
    }
  },

  clearSlotImg(kind) {
    document.getElementById(kind === 'large' ? 'fLargeImg' : 'fSmallImg').value = '';
    this.isDirty = true;
    this.updateDirtyHint();
    this.renderPreview();
  },

  /* ================= Image Library ================= */
  async loadImages() {
    const { ok, data } = await DAUI.api('/api/my/images' + this.qSlug());
    if (!ok) return;
    const box = document.getElementById('imgGallery');
    box.innerHTML = '';
    (data.images || []).forEach(img => {
      const tile = document.createElement('div');
      tile.className = 'img-tile';
      const elImg = document.createElement('img');
      elImg.src = img.url;
      elImg.alt = 'img';
      const nm = document.createElement('div');
      nm.className = 'name';
      nm.textContent = `${img.orig_name || img.filename} (${img.width}x${img.height})`;
      const acts = document.createElement('div');
      acts.className = 'row-actions';
      acts.style.justifyContent = 'center';

      const bL = document.createElement('button');
      bL.type = 'button'; bL.className = 'sec xs'; bL.textContent = DAUI.t('sub_lib_set_large');
      bL.onclick = () => this.applyLibImg('large', img.filename);
      const bS = document.createElement('button');
      bS.type = 'button'; bS.className = 'sec xs'; bS.textContent = DAUI.t('sub_lib_set_small');
      bS.onclick = () => this.applyLibImg('small', img.filename);
      const bC = document.createElement('button');
      bC.type = 'button'; bC.className = 'sec xs'; bC.textContent = DAUI.t('sub_lib_copy_url');
      bC.onclick = () => DAUI.copyText(img.full_url, bC);
      const bD = document.createElement('button');
      bD.type = 'button'; bD.className = 'danger xs'; bD.textContent = DAUI.t('sub_lib_del_short');
      bD.onclick = () => this.deleteLibImg(img.filename);

      acts.append(bL, bS, bC, bD);
      tile.append(elImg, nm, acts);
      box.appendChild(tile);
    });
  },

  applyLibImg(kind, filename) {
    document.getElementById(kind === 'large' ? 'fLargeImg' : 'fSmallImg').value = filename;
    this.isDirty = true;
    this.updateDirtyHint();
    this.renderPreview();
    DAUI.showMsg(document.getElementById('libMsg'), `${DAUI.t('sub_lib_applied_prefix')}#${this.currentSlot}${DAUI.t('sub_lib_applied_suffix')}`);
  },

  async uploadToLib() {
    const msg = document.getElementById('libMsg');
    const inp = document.getElementById('libUploadFile');
    if (!inp.files[0]) return DAUI.showMsg(msg, DAUI.t('msg_pick_img'), true);
    const fd = new FormData();
    fd.append('file', inp.files[0]);
    const { ok, data } = await DAUI.api('/api/my/upload/image' + this.qSlug(), { method: 'POST', body: fd });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('upload_failed'), true);
    inp.value = '';
    DAUI.showMsg(msg, DAUI.t('sub_lib_uploaded') + data.filename);
    this.loadImages();
  },

  async deleteLibImg(filename) {
    const yes = await DAUI.confirm(DAUI.t('delete'), DAUI.t('sub_lib_del_confirm'), { btnClass: 'danger' });
    if (!yes) return;
    await DAUI.api(`/api/my/images/${encodeURIComponent(filename)}${this.qSlug()}`, { method: 'DELETE' });
    this.loadImages();
    this.loadOverview();
  },

  /* ================= Schedules ================= */
  async loadSchedules() {
    const { ok, data } = await DAUI.api('/api/my/schedules' + this.qSlug());
    if (!ok) return;
    const tb = document.getElementById('schRows');
    tb.innerHTML = '';
    (data.schedules || []).forEach(s => {
      const tr = document.createElement('tr');
      const actMap = {
        start_exclusive: `${DAUI.t('sub_sch_act_excl_short')} #${s.slot_index}`,
        start_slot: `${DAUI.t('sub_sch_act_start_short')} #${s.slot_index}`,
        stop_slot: `${DAUI.t('sub_sch_act_stop_short')} #${s.slot_index}`,
        stop_all: DAUI.t('sub_sch_act_stopall'),
      };
      tr.innerHTML = `<td>${DAUI.esc(s.name)}</td><td><code>${DAUI.esc(s.trigger_time)}</code> <span class="muted">${DAUI.esc(s.timezone)}</span></td><td>${DAUI.esc(s.days_of_week)}</td><td>${DAUI.esc(actMap[s.action] || s.action)}</td><td>${DAUI.esc(s.enabled ? DAUI.t('enabled') : DAUI.t('disabled'))}</td><td></td>`;
      const tdAct = tr.lastElementChild;
      const bT = document.createElement('button');
      bT.type = 'button'; bT.className = 'sec xs'; bT.textContent = s.enabled ? DAUI.t('disable') : DAUI.t('enable');
      bT.onclick = () => this.toggleSchedule(s);
      const bD = document.createElement('button');
      bD.type = 'button'; bD.className = 'danger xs'; bD.style.marginLeft = '6px'; bD.textContent = DAUI.t('delete');
      bD.onclick = () => this.deleteSchedule(s.id);
      tdAct.append(bT, bD);
      tb.appendChild(tr);
    });
  },

  async createSchedule() {
    const msg = document.getElementById('schMsg');
    const days = Array.from(document.querySelectorAll('#sDays input:checked')).map(c => c.value).join(',');
    const body = {
      name: document.getElementById('sName').value.trim() || DAUI.t('sub_sch_default_name'),
      enabled: true,
      days_of_week: days,
      trigger_time: document.getElementById('sTime').value,
      timezone: document.getElementById('sTz').value.trim() || 'Asia/Taipei',
      action: document.getElementById('sAction').value,
      slot_index: parseInt(document.getElementById('sSlot').value, 10) || 1,
    };
    const { ok, data } = await DAUI.api('/api/my/schedules' + this.qSlug(), { method: 'POST', json: body });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('save_failed'), true);
    document.getElementById('sName').value = '';
    DAUI.showMsg(msg, DAUI.t('sub_sch_added'));
    this.loadSchedules();
  },

  async toggleSchedule(s) {
    const body = {
      name: s.name, enabled: !s.enabled, days_of_week: s.days_of_week,
      trigger_time: s.trigger_time, timezone: s.timezone, action: s.action, slot_index: s.slot_index,
    };
    await DAUI.api(`/api/my/schedules/${s.id}${this.qSlug()}`, { method: 'PUT', json: body });
    this.loadSchedules();
  },

  async deleteSchedule(id) {
    await DAUI.api(`/api/my/schedules/${id}${this.qSlug()}`, { method: 'DELETE' });
    this.loadSchedules();
  },

  /* ================= Webhook ================= */
  async loadWebhook() {
    const { ok, data } = await DAUI.api('/api/my/webhook' + this.qSlug());
    if (!ok) return;
    this.whEnabled = !!data.webhook_enabled;
    document.getElementById('whEndpoint').textContent = data.endpoint_url;
    document.getElementById('whPrefix').textContent = data.has_key ? data.webhook_key_prefix : DAUI.t('sub_wh_not_gen');
    document.getElementById('whStatusText').textContent = this.whEnabled ? DAUI.t('enabled') : DAUI.t('disabled');
    document.getElementById('whCurlExample').textContent =
`curl -X POST "${data.endpoint_url}" \\
  -H "Content-Type: application/json" \\
  -H "X-API-Key: <YOUR_API_KEY>" \\
  -d '{"action":"start_exclusive","slot":1,"details":"Triggered by Shortcut"}'`;
  },

  async rotateWebhook() {
    const msg = document.getElementById('whMsg');
    const { ok, data } = await DAUI.api('/api/my/webhook/rotate' + this.qSlug(), { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    document.getElementById('whNewKeyVal').textContent = data.api_key;
    document.getElementById('whNewKeyBox').classList.remove('hidden');
    DAUI.showMsg(msg, DAUI.t('sub_wh_rotated'));
    this.loadWebhook();
  },

  async toggleWebhook() {
    const msg = document.getElementById('whMsg');
    const { ok, data } = await DAUI.api('/api/my/webhook' + this.qSlug(), {
      method: 'PATCH', json: { enabled: !this.whEnabled, revoke: false },
    });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('sub_wh_toggled'));
    this.loadWebhook();
  },

  async revokeWebhook() {
    const yes = await DAUI.confirm(DAUI.t('sub_wh_revoke_btn'), DAUI.t('sub_wh_revoke_confirm'), { btnClass: 'danger' });
    if (!yes) return;
    await DAUI.api('/api/my/webhook' + this.qSlug(), { method: 'PATCH', json: { revoke: true } });
    document.getElementById('whNewKeyBox').classList.add('hidden');
    this.loadWebhook();
  },

  /* ================= Account Security & Personal TOTP 2FA ================= */
  renderAccountSection() {
    if (!this.overview) return;
    const isSelf = this.overview.is_self !== false;
    document.getElementById('pwNotSelfHint').classList.toggle('hidden', isSelf);
    document.getElementById('pwSelfFormWrap').classList.toggle('hidden', !isSelf);
    if (isSelf) {
      this.loadMy2FAStatus();
    }
  },

  async changeMyPassword() {
    const msg = document.getElementById('pwMsg');
    const cur = document.getElementById('myCurPw').value;
    const nw = document.getElementById('myNewPw').value.trim();
    const cf = document.getElementById('myConfirmPw').value.trim();
    if (nw.length < 6) return DAUI.showMsg(msg, DAUI.t('sub_pw_too_short'), true);
    if (nw !== cf) return DAUI.showMsg(msg, DAUI.t('sub_pw_mismatch'), true);

    const { ok, data } = await DAUI.api('/api/my/password', {
      method: 'POST', json: { current_password: cur, new_password: nw },
    });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    document.getElementById('myCurPw').value = '';
    document.getElementById('myNewPw').value = '';
    document.getElementById('myConfirmPw').value = '';
    DAUI.showMsg(msg, DAUI.t('sub_pw_ok'));
  },

  async loadMy2FAStatus() {
    const { ok, data } = await DAUI.api('/api/my/2fa/status');
    if (!ok) return;
    const on = !!data.totp_enabled;
    const b = document.getElementById('myTotpBadge');
    b.textContent = on ? DAUI.t('enabled') : DAUI.t('disabled');
    b.className = on ? 'badge ok' : 'badge warn';
    document.getElementById('myTotpEnableArea').classList.toggle('hidden', on);
    document.getElementById('myTotpDisableArea').classList.toggle('hidden', !on);
  },

  async setupMy2FA() {
    const msg = document.getElementById('myTotpMsg');
    const { ok, data } = await DAUI.api('/api/my/2fa/setup', { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    document.getElementById('myTotpSecret').textContent = data.secret;
    document.getElementById('myTotpUri').textContent = data.otpauth_uri || '';
    const svg = window.DAUIQR ? window.DAUIQR.generateSVG(data.otpauth_uri, 152) : '';
    document.getElementById('myQrMount').innerHTML = svg || `<span class="muted">${DAUI.esc(DAUI.t('qr_fallback_hint'))}</span>`;
    document.getElementById('myTotpSetupBox').classList.remove('hidden');
  },

  async verifyMy2FA() {
    const msg = document.getElementById('myTotpMsg');
    const code = document.getElementById('myTotpVerifyCode').value.trim();
    const { ok, data } = await DAUI.api('/api/my/2fa/verify', { method: 'POST', json: { code } });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('adm_2fa_enabled_ok'));
    document.getElementById('myTotpSetupBox').classList.add('hidden');
    document.getElementById('myTotpVerifyCode').value = '';
    await this.loadMy2FAStatus();
  },

  async disableMy2FA() {
    const msg = document.getElementById('myTotpMsg');
    const { ok, data } = await DAUI.api('/api/my/2fa/disable', {
      method: 'POST',
      json: {
        password: document.getElementById('myDis2faPass').value,
        code: document.getElementById('myDis2faCode').value.trim(),
      },
    });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('adm_2fa_disabled_ok'));
    document.getElementById('myDis2faPass').value = '';
    document.getElementById('myDis2faCode').value = '';
    await this.loadMy2FAStatus();
  },
};

SubApp.init();
