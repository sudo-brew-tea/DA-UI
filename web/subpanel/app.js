// SPDX-License-Identifier: AGPL-3.0-or-later
const SubApp = {
  slug: '',
  overview: null,
  currentSlot: 1,
  isDirty: false,
  imgVer: Date.now(),
  whEnabled: false,
  currentSection: 'presets',

  qSlug() {
    return '?slug=' + encodeURIComponent(this.slug);
  },

  async init() {
    const m = location.pathname.match(/^\/u\/([^/]+)/);
    this.slug = m ? decodeURIComponent(m[1]) : '';
    document.getElementById('slugBadge').textContent = this.slug;

    await DAUI.initI18n('langMount', () => {
      if (this.overview) {
        this.renderGlobalHeader();
        this.renderCurrentSlotMeta();
        this.renderPreview();
        if (this.currentSection === 'images') this.loadImages();
        if (this.currentSection === 'schedules') this.loadSchedules();
        if (this.currentSection === 'webhook') this.loadWebhook();
      }
    });

    const formRoot = document.getElementById('presetFormRoot');
    formRoot.addEventListener('input', e => {
      if (e.target && e.target.id && e.target.id.startsWith('f')) this.isDirty = true;
    });
    formRoot.addEventListener('change', e => {
      if (e.target && e.target.id && e.target.id.startsWith('f')) this.isDirty = true;
    });

    await this.loadOverview();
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

  switchSection(name, btn) {
    this.currentSection = name;
    ['presets', 'images', 'schedules', 'webhook', 'account'].forEach(s => {
      document.getElementById('sec-' + s).classList.toggle('hidden', s !== name);
    });
    document.querySelectorAll('.tab').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    if (name === 'images') this.loadImages();
    if (name === 'schedules') this.loadSchedules();
    if (name === 'webhook') this.loadWebhook();
    if (name === 'account') this.renderAccountSection();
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
  },

  renderSlotTabs() {
    const box = document.getElementById('slotTabs');
    box.innerHTML = '';
    this.overview.instances.forEach(inst => {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'slot-btn' + (inst.slot_index === this.currentSlot ? ' active' : '');
      const left = document.createElement('span');
      left.textContent = `#${inst.slot_index} ${inst.profile_name}`;
      const dot = document.createElement('span');
      dot.className = 'dot' + (inst.keepalive_active ? ' live' : '');
      btn.appendChild(left);
      btn.appendChild(dot);
      btn.onclick = () => {
        if (inst.slot_index === this.currentSlot) return;
        if (this.isDirty && !confirm(DAUI.t('dirty_confirm'))) return;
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
    document.getElementById('curSlotHeading').textContent = `${DAUI.t('sub_slot_prefix')}${inst.slot_index}：${inst.profile_name}`;
    document.getElementById('curSlotLiveBadge').classList.toggle('hidden', !isLive);
    document.getElementById('curSlotManualBadge').classList.toggle('hidden', !(this.overview.can_manual_json && inst.manual_mode));

    let info = isLive ? DAUI.t('sub_status_live') : DAUI.t('sub_status_stopped');
    if (inst.last_push_at) info += '｜' + DAUI.t('sub_last_push') + inst.last_push_at;
    if (inst.last_error) info += '｜' + DAUI.t('sub_last_err') + inst.last_error;
    document.getElementById('curSlotPushInfo').textContent = info;
  },

  renderCurrentSlot() {
    const inst = this.getInst();
    if (!inst) return;
    const isLive = !!inst.keepalive_active;
    const hasDc = !!this.overview.discord;
    const ready = !!this.overview.rule_a_ready;

    this.renderCurrentSlotMeta();

    document.getElementById('btnStartPush').classList.toggle('hidden', !hasDc || !ready || isLive);
    document.getElementById('btnSyncPush').classList.toggle('hidden', !hasDc || !ready || !isLive);
    document.getElementById('btnRecreatePush').classList.toggle('hidden', !hasDc || !ready || !isLive);
    document.getElementById('btnStopPush').classList.toggle('hidden', !hasDc || !isLive);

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

    const manCard = document.getElementById('manualJsonCard');
    const lockHint = document.getElementById('manualLockedHint');
    if (this.overview.can_manual_json) {
      manCard.classList.remove('hidden');
      lockHint.classList.add('hidden');
      document.getElementById('fManualMode').checked = !!inst.manual_mode;
      document.getElementById('fManualJson').value = inst.manual_json || '';
    } else {
      manCard.classList.add('hidden');
      lockHint.classList.toggle('hidden', this.overview.viewer_role !== 'admin');
    }

    const srcCard = document.getElementById('sourceViewCard');
    if (this.overview.can_show_json || this.overview.can_manual_json) {
      srcCard.classList.remove('hidden');
      document.getElementById('sourceCodeView').textContent = inst.effective_json || '{}';
    } else {
      srcCard.classList.add('hidden');
    }

    this.toggleTimerInputs();
    this.isDirty = false;
    this.renderPreview();
  },

  toggleTimerInputs() {
    const mode = document.getElementById('fTimerMode').value;
    document.getElementById('wrapCustomStart').classList.toggle('hidden', mode !== 'custom_start' && mode !== 'countdown');
    document.getElementById('wrapCountdownEnd').classList.toggle('hidden', mode !== 'countdown');
  },

  resolvePreviewImg(val) {
    val = (val || '').trim();
    if (!val) return '';
    if (/^[a-f0-9]{32}\.png$/.test(val)) return '/assets/png/' + val;
    if (val.startsWith('https://') || val.startsWith('http://')) return val;
    return '';
  },

  renderPreview() {
    if (!this.overview) return;
    const t = DAUI.t('type_' + document.getElementById('fType').value, 'Playing');
    const p = document.getElementById('fPlatform').value;
    document.getElementById('pvTopMeta').textContent = `${t} | ${p}`;
    document.getElementById('pvTitle').textContent = document.getElementById('fTitle').value || '(Untitled)';
    document.getElementById('pvDetails').textContent = document.getElementById('fDetails').value || '';
    const st = document.getElementById('fState').value || '';
    const ps = parseInt(document.getElementById('fPartySize').value || '0', 10);
    const pm = parseInt(document.getElementById('fPartyMax').value || '0', 10);
    document.getElementById('pvState').textContent = (ps > 0 && pm >= ps) ? `${st} (${ps} of ${pm})`.trim() : st;

    const tm = document.getElementById('fTimerMode').value;
    document.getElementById('pvExtra').textContent = tm === 'none' ? '' : `Timer: ${tm}`;

    const largeSrc = this.resolvePreviewImg(document.getElementById('fLargeImg').value) || this.overview.default_png_url || '';
    DAUI.setImgIfChanged(document.getElementById('pvLargeImg'), largeSrc, this.imgVer);
    document.getElementById('pvLargeEmpty').classList.toggle('hidden', !!largeSrc);

    const smallSrc = this.resolvePreviewImg(document.getElementById('fSmallImg').value);
    DAUI.setImgIfChanged(document.getElementById('pvSmallImg'), smallSrc, this.imgVer);

    const box = document.getElementById('pvButtons');
    box.innerHTML = '';
    [
      [document.getElementById('fBtn1Label').value.trim(), document.getElementById('fBtn1Url').value.trim()],
      [document.getElementById('fBtn2Label').value.trim(), document.getElementById('fBtn2Url').value.trim()],
    ].forEach(([lbl, url]) => {
      if (lbl && url) {
        const a = document.createElement('a');
        a.className = 'btn sec sm'; a.href = url; a.target = '_blank'; a.rel = 'noopener noreferrer';
        a.textContent = lbl;
        box.appendChild(a);
      }
    });
  },

  fillManualTemplate() {
    const inst = this.getInst();
    if (!inst) return;
    const domain = this.overview.domain;
    const toPub = ref => (/^[a-f0-9]{32}\.png$/.test(ref) ? `https://${domain}/assets/png/${ref}` : ref);
    const tpl = {
      name: document.getElementById('fTitle').value.trim() || 'DA-UI Activity',
      type: parseInt(document.getElementById('fType').value, 10),
      platform: document.getElementById('fPlatform').value || 'desktop',
    };
    const sdt = parseInt(document.getElementById('fDisplayType').value, 10);
    if (sdt !== 0) tpl.status_display_type = sdt;
    const det = document.getElementById('fDetails').value.trim();
    if (det) {
      tpl.details = det;
      const du = document.getElementById('fDetailsUrl').value.trim();
      if (du) tpl.details_url = du;
    }
    const st = document.getElementById('fState').value.trim();
    if (st) {
      tpl.state = st;
      const su = document.getElementById('fStateUrl').value.trim();
      if (su) tpl.state_url = su;
    }
    const assets = {};
    const li = document.getElementById('fLargeImg').value.trim(); if (li) assets.large_image = toPub(li);
    const lt = document.getElementById('fLargeText').value.trim(); if (lt) assets.large_text = lt;
    const lu = document.getElementById('fLargeUrl').value.trim(); if (lu) assets.large_url = lu;
    const si = document.getElementById('fSmallImg').value.trim(); if (si) assets.small_image = toPub(si);
    const smt = document.getElementById('fSmallText').value.trim(); if (smt) assets.small_text = smt;
    const smu = document.getElementById('fSmallUrl').value.trim(); if (smu) assets.small_url = smu;
    if (Object.keys(assets).length > 0) tpl.assets = assets;
    const btns = [];
    const b1l = document.getElementById('fBtn1Label').value.trim(), b1u = document.getElementById('fBtn1Url').value.trim();
    const b2l = document.getElementById('fBtn2Label').value.trim(), b2u = document.getElementById('fBtn2Url').value.trim();
    if (b1l && b1u) btns.push({ label: b1l, url: b1u });
    if (b2l && b2u) btns.push({ label: b2l, url: b2u });
    if (btns.length > 0) tpl.buttons = btns;
    document.getElementById('fManualJson').value = JSON.stringify(tpl, null, 2);
    this.isDirty = true;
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
      party_size: parseInt(document.getElementById('fPartySize').value || '0', 10),
      party_max: parseInt(document.getElementById('fPartyMax').value || '0', 10),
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
    DAUI.showMsg(msg, `${DAUI.t('sub_slot_prefix')}${this.currentSlot} ${DAUI.t('msg_saved')} (${data.updated_at})${data.sync_note || ''}`);
    await this.loadOverview();
  },

  bindDiscord() {
    location.href = `/api/discord/authorize?from=subpanel&slug=${encodeURIComponent(this.slug)}`;
  },

  async startSlot() {
    const msg = document.getElementById('dcActionMsg');
    if (this.overview && this.overview.active_count >= 1) {
      if (!confirm(DAUI.t('dual_confirm'))) return;
    }
    const { ok, data } = await DAUI.api(`/api/my/instances/${this.currentSlot}/start${this.qSlug()}`, { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, `${DAUI.t('sub_slot_prefix')}${this.currentSlot} ${DAUI.t('msg_started')}${data.note || ''}`);
    await this.loadOverview();
  },

  async syncSlot() {
    const msg = document.getElementById('dcActionMsg');
    const { ok, data } = await DAUI.api(`/api/my/instances/${this.currentSlot}/push${this.qSlug()}`, { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, `${DAUI.t('msg_synced')}${data.note || ''}`);
    await this.loadOverview();
  },

  async recreateSlot() {
    const msg = document.getElementById('dcActionMsg');
    const { ok, data } = await DAUI.api(`/api/my/instances/${this.currentSlot}/recreate${this.qSlug()}`, { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, `${DAUI.t('msg_recreated')}${data.note || ''}`);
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
    if (!confirm(DAUI.t('msg_unbind_confirm'))) return;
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

    // 僅更新對應圖片欄位、快取版本號與預覽圖，絕不呼叫 loadOverview() 覆蓋尚未存檔的表單內容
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
    this.renderPreview();
  },

  // ================= 個人圖片庫 =================
  async loadImages() {
    const { ok, data } = await DAUI.api('/api/my/images' + this.qSlug());
    if (!ok) return;
    const box = document.getElementById('imgGallery');
    box.innerHTML = '';
    (data.images || []).forEach(img => {
      const tile = document.createElement('div');
      tile.className = 'img-tile';
      tile.innerHTML = `<img src="${img.url}" alt="img"><div class="name"></div>`;
      tile.querySelector('.name').textContent = `${img.orig_name || img.filename} (${img.width}x${img.height})`;
      const acts = document.createElement('div');
      acts.className = 'row-actions';
      acts.style.justifyContent = 'center';

      const bL = document.createElement('button');
      bL.className = 'sec sm'; bL.textContent = DAUI.t('sub_lib_set_large');
      bL.onclick = () => this.applyLibImg('large', img.filename);
      acts.appendChild(bL);

      const bS = document.createElement('button');
      bS.className = 'sec sm'; bS.textContent = DAUI.t('sub_lib_set_small');
      bS.onclick = () => this.applyLibImg('small', img.filename);
      acts.appendChild(bS);

      const bC = document.createElement('button');
      bC.className = 'sec sm'; bC.textContent = DAUI.t('sub_lib_copy_url');
      bC.onclick = () => DAUI.copyText(img.full_url, bC);
      acts.appendChild(bC);

      const bD = document.createElement('button');
      bD.className = 'danger sm'; bD.textContent = DAUI.t('sub_lib_del_short');
      bD.onclick = () => this.deleteLibImg(img.filename);
      acts.appendChild(bD);

      tile.appendChild(acts);
      box.appendChild(tile);
    });
  },

  applyLibImg(kind, filename) {
    document.getElementById(kind === 'large' ? 'fLargeImg' : 'fSmallImg').value = filename;
    this.isDirty = true;
    this.renderPreview();
    DAUI.showMsg(
      document.getElementById('libMsg'),
      DAUI.t(kind === 'large' ? 'sub_lib_applied_large' : 'sub_lib_applied_small')
    );
  },

  async uploadToLib() {
    const msg = document.getElementById('libMsg');
    const inp = document.getElementById('libUploadFile');
    const f = inp.files[0];
    if (!f) return DAUI.showMsg(msg, DAUI.t('msg_pick_img'), true);
    const fd = new FormData();
    fd.append('file', f);
    const { ok, data } = await DAUI.api('/api/my/upload/image' + this.qSlug(), { method: 'POST', body: fd });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('upload_failed'), true);
    inp.value = '';
    DAUI.showMsg(msg, DAUI.t('sub_lib_upload_ok') + data.filename);
    this.loadImages();
  },

  async deleteLibImg(filename) {
    if (!confirm(DAUI.t('sub_lib_del_confirm'))) return;
    await DAUI.api(`/api/my/images/${encodeURIComponent(filename)}${this.qSlug()}`, { method: 'DELETE' });
    this.loadImages();
    this.loadOverview();
  },

  // ================= 時段自動排程 =================
  async loadSchedules() {
    const { ok, data } = await DAUI.api('/api/my/schedules' + this.qSlug());
    if (!ok) return;
    const tb = document.getElementById('schRows');
    tb.innerHTML = '';
    (data.schedules || []).forEach(s => {
      const tr = document.createElement('tr');
      tr.innerHTML = '<td></td><td></td><td></td><td></td><td></td><td></td>';
      tr.children[0].textContent = s.name;
      tr.children[1].textContent = `${s.trigger_time} (${s.timezone})`;
      tr.children[2].textContent = s.days_of_week;
      tr.children[3].textContent = `${s.action} -> #${s.slot_index}`;
      tr.children[4].textContent = s.enabled ? 'ON' : 'OFF';
      const acts = document.createElement('div');
      acts.className = 'row-actions';
      const bt = document.createElement('button');
      bt.className = 'sec sm'; bt.textContent = s.enabled ? DAUI.t('disable') : DAUI.t('enable');
      bt.onclick = () => this.toggleSchedule(s);
      acts.appendChild(bt);
      const bd = document.createElement('button');
      bd.className = 'danger sm'; bd.textContent = DAUI.t('delete');
      bd.onclick = () => this.deleteSchedule(s.id);
      acts.appendChild(bd);
      tr.children[5].appendChild(acts);
      tb.appendChild(tr);
    });
  },

  async createSchedule() {
    const msg = document.getElementById('schMsg');
    const days = Array.from(document.querySelectorAll('#sDays input:checked')).map(c => c.value).join(',');
    const body = {
      name: document.getElementById('sName').value,
      enabled: true,
      days_of_week: days,
      trigger_time: document.getElementById('sTime').value,
      timezone: document.getElementById('sTz').value.trim(),
      action: document.getElementById('sAction').value,
      slot_index: parseInt(document.getElementById('sSlot').value, 10),
    };
    const { ok, data } = await DAUI.api('/api/my/schedules' + this.qSlug(), { method: 'POST', json: body });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('sub_sch_added'));
    document.getElementById('sName').value = '';
    this.loadSchedules();
  },

  async toggleSchedule(s) {
    const body = {
      name: s.name,
      enabled: !s.enabled,
      days_of_week: s.days_of_week,
      trigger_time: s.trigger_time,
      timezone: s.timezone,
      action: s.action,
      slot_index: s.slot_index,
    };
    await DAUI.api(`/api/my/schedules/${s.id}${this.qSlug()}`, { method: 'PUT', json: body });
    this.loadSchedules();
  },

  async deleteSchedule(id) {
    await DAUI.api(`/api/my/schedules/${id}${this.qSlug()}`, { method: 'DELETE' });
    this.loadSchedules();
  },

  // ================= 個人 Webhook =================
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
    if (!confirm(DAUI.t('sub_wh_revoke_confirm'))) return;
    await DAUI.api('/api/my/webhook' + this.qSlug(), { method: 'PATCH', json: { revoke: true } });
    document.getElementById('whNewKeyBox').classList.add('hidden');
    this.loadWebhook();
  },

  // ================= 帳號安全（自助改密碼） =================
  renderAccountSection() {
    if (!this.overview) return;
    const isSelf = this.overview.is_self !== false;
    const hint = document.getElementById('pwNotSelfHint');
    const wrap = document.getElementById('pwSelfFormWrap');
    if (hint) hint.classList.toggle('hidden', isSelf);
    if (wrap) wrap.classList.toggle('hidden', !isSelf);
  },

  async changeMyPassword() {
    const msg = document.getElementById('pwMsg');
    const cur = document.getElementById('myCurPw').value;
    const nw = document.getElementById('myNewPw').value;
    const cf = document.getElementById('myConfirmPw').value;
    if (nw.length < 6) return DAUI.showMsg(msg, DAUI.t('sub_pw_too_short'), true);
    if (nw !== cf) return DAUI.showMsg(msg, DAUI.t('sub_pw_mismatch'), true);

    const { ok, data } = await DAUI.api('/api/my/password', {
      method: 'POST',
      json: { current_password: cur, new_password: nw },
    });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    document.getElementById('myCurPw').value = '';
    document.getElementById('myNewPw').value = '';
    document.getElementById('myConfirmPw').value = '';
    DAUI.showMsg(msg, DAUI.t('sub_pw_ok'));
  },
};

SubApp.init();
