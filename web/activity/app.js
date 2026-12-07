// SPDX-License-Identifier: AGPL-3.0-or-later
const ActApp = {
  overview: null,
  currentSlot: 1,
  imgVer: Date.now(),

  // 透過 Discord URL Mapping (/ -> domain/activity) 重寫本地圖床路徑
  proxyAssetURL(u) {
    if (!u) return '';
    if (u.startsWith('/assets/png/')) return './assets/png/' + u.slice('/assets/png/'.length);
    return u;
  },

  showState(title, desc, unboundUrl) {
    document.getElementById('stateCard').classList.remove('hidden');
    document.getElementById('remoteBox').classList.add('hidden');
    document.getElementById('stateTitle').textContent = title;
    document.getElementById('stateDesc').textContent = desc || '';
    const ub = document.getElementById('unboundUrlBox');
    if (unboundUrl) {
      document.getElementById('unboundUrlVal').textContent = unboundUrl;
      ub.classList.remove('hidden');
    } else {
      ub.classList.add('hidden');
    }
  },

  async init() {
    await DAUI.initI18n('langMount', () => {
      if (this.overview) {
        this.renderSlot();
        this.loadImages();
      }
    });

    const { ok, data: cfg } = await DAUI.api('./api/config');
    if (ok && cfg && cfg.version) {
      const vb = document.getElementById('verBadge');
      if (vb) vb.textContent = cfg.version;
      const fv = document.getElementById('footerVer');
      if (fv) fv.textContent = cfg.version;
    }
    if (!ok || !cfg.enabled || !cfg.client_id) {
      return this.showState(DAUI.t('act_disabled'), '');
    }

    const qp = new URLSearchParams(location.search);
    if (!qp.get('frame_id') || !window.DiscordSDKLib || !window.DiscordSDKLib.DiscordSDK) {
      return this.showState(DAUI.t('act_outside'), `https://${cfg.domain}/app`);
    }

    try {
      const sdk = new window.DiscordSDKLib.DiscordSDK(cfg.client_id);
      await sdk.ready();

      const { code } = await sdk.commands.authorize({
        client_id: cfg.client_id,
        response_type: 'code',
        scope: ['identify'],
      });

      const authRes = await DAUI.api('./api/auth', { method: 'POST', json: { code } });
      if (!authRes.ok) {
        return this.showState(DAUI.t('act_auth_fail'), authRes.data.detail || 'Error');
      }
      if (!authRes.data.bound) {
        return this.showState(
          DAUI.t('act_unbound_title'),
          DAUI.t('act_unbound_desc'),
          `https://${authRes.data.domain}/app`
        );
      }

      await sdk.commands.authenticate({ access_token: authRes.data.discord_access_token });
      // 短效 JWT 僅保存於記憶體，不寫入 Cookie 或 localStorage
      DAUI.authToken = authRes.data.panel_jwt;

      document.getElementById('stateCard').classList.add('hidden');
      document.getElementById('remoteBox').classList.remove('hidden');
      await Promise.all([this.loadOverview(), this.loadImages()]);
    } catch (err) {
      this.showState(DAUI.t('act_sdk_err'), String(err && err.message ? err.message : err));
    }
  },

  getInst() {
    if (!this.overview) return null;
    return this.overview.instances.find(x => x.slot_index === this.currentSlot) || this.overview.instances[0];
  },

  async loadOverview() {
    const { ok, data } = await DAUI.api('./api/overview');
    if (!ok) {
      return this.showState(DAUI.t('act_session_expired'), data.detail || '');
    }
    this.overview = data;
    this.imgVer = Date.now();

    const ub = document.getElementById('actUserBadge');
    ub.textContent = data.username;
    ub.classList.remove('hidden');

    const ab = document.getElementById('actActiveBadge');
    ab.textContent = `${data.active_count}/${data.max_active_instances} LIVE`;
    ab.classList.toggle('hidden', data.active_count === 0);
    document.getElementById('actStopAll').classList.toggle('hidden', data.active_count === 0);

    this.renderTabs();
    this.renderSlot();
  },

  renderTabs() {
    const box = document.getElementById('actSlotTabs');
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
        this.currentSlot = inst.slot_index;
        DAUI.showMsg(document.getElementById('actMsg'), '');
        DAUI.showMsg(document.getElementById('actImgMsg'), '');
        this.renderTabs();
        this.renderSlot();
      };
      box.appendChild(btn);
    });
  },

  renderSlot() {
    const inst = this.getInst();
    if (!inst) return;
    const isLive = !!inst.keepalive_active;
    const ready = !!this.overview.rule_a_ready;
    const isManual = !!inst.manual_mode;

    const slotPrefix = `${DAUI.t('sub_slot_prefix')}${inst.slot_index}`;
    document.getElementById('actSlotHead').textContent = (inst.profile_name && inst.profile_name !== slotPrefix)
      ? `${slotPrefix}: ${inst.profile_name}`
      : slotPrefix;
    document.getElementById('actSlotLive').classList.toggle('hidden', !isLive);
    document.getElementById('actSlotManualBadge').classList.toggle('hidden', !isManual);
    document.getElementById('actManualWarn').classList.toggle('hidden', !isManual);

    let info = isLive ? 'LIVE' : DAUI.t('sub_status_stopped');
    if (inst.last_push_at) info += ' | ' + inst.last_push_at;
    if (inst.last_error) info += ' | ' + inst.last_error;
    document.getElementById('actSlotInfo').textContent = info;

    document.getElementById('actBtnStart').classList.toggle('hidden', !ready || isLive);
    document.getElementById('actBtnSync').classList.toggle('hidden', !ready || !isLive);
    document.getElementById('actBtnRecreate').classList.toggle('hidden', !ready || !isLive);
    document.getElementById('actBtnStop').classList.toggle('hidden', !isLive);

    document.getElementById('afTitle').value = inst.display_title || '';
    document.getElementById('afType').value = String(inst.activity_type || 0);
    document.getElementById('afPlatform').value = inst.platform || 'desktop';
    document.getElementById('afDetails').value = inst.details || '';
    document.getElementById('afState').value = inst.state || '';
    document.getElementById('afB1L').value = inst.button1_label || '';
    document.getElementById('afB1U').value = inst.button1_url || '';
    document.getElementById('afB2L').value = inst.button2_label || '';
    document.getElementById('afB2U').value = inst.button2_url || '';

    this.renderPreview();
  },

  renderPreview() {
    const inst = this.getInst();
    if (!inst) return;
    document.getElementById('apvMeta').textContent = `${DAUI.t('type_' + document.getElementById('afType').value)} | ${document.getElementById('afPlatform').value}`;
    document.getElementById('apvTitle').textContent = document.getElementById('afTitle').value || '(Untitled)';
    document.getElementById('apvDetails').textContent = document.getElementById('afDetails').value || '';
    document.getElementById('apvState').textContent = document.getElementById('afState').value || '';

    const lSrc = this.proxyAssetURL(inst.large_image_url || this.overview.default_png_url || '');
    DAUI.setImgIfChanged(document.getElementById('apvLarge'), lSrc, this.imgVer);
    document.getElementById('apvLargeEmpty').classList.toggle('hidden', !!lSrc);

    const sSrc = this.proxyAssetURL(inst.small_image_url || '');
    DAUI.setImgIfChanged(document.getElementById('apvSmall'), sSrc, this.imgVer);
  },

  async saveSlot() {
    const inst = this.getInst();
    if (!inst) return;
    const msg = document.getElementById('actMsg');
    // 完整保留其餘進階欄位，僅更新遙控面板表單項目
    const body = {
      profile_name: inst.profile_name,
      display_title: document.getElementById('afTitle').value,
      activity_type: parseInt(document.getElementById('afType').value, 10),
      platform: document.getElementById('afPlatform').value,
      status_display_type: inst.status_display_type || 0,
      details: document.getElementById('afDetails').value,
      details_url: inst.details_url || '',
      state: document.getElementById('afState').value,
      state_url: inst.state_url || '',
      large_image: inst.large_image || '',
      large_text: inst.large_text || '',
      large_url: inst.large_url || '',
      small_image: inst.small_image || '',
      small_text: inst.small_text || '',
      small_url: inst.small_url || '',
      button1_label: document.getElementById('afB1L').value,
      button1_url: document.getElementById('afB1U').value,
      button2_label: document.getElementById('afB2L').value,
      button2_url: document.getElementById('afB2U').value,
      timer_mode: inst.timer_mode || 'elapsed',
      custom_start_epoch: inst.custom_start_epoch || 0,
      countdown_end_epoch: inst.countdown_end_epoch || 0,
      party_size: inst.party_size || 0,
      party_max: inst.party_max || 0,
      is_enabled: inst.is_enabled,
    };
    const { ok, data } = await DAUI.api(`./api/instances/${this.currentSlot}`, { method: 'PUT', json: body });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('save_failed'), true);
    DAUI.showMsg(msg, DAUI.t('msg_saved') + (data.sync_note || ''));
    await this.loadOverview();
  },

  async startSlot() {
    const msg = document.getElementById('actMsg');
    if (this.overview && this.overview.active_count >= 1) {
      const yes = await DAUI.confirm(DAUI.t('btn_start'), DAUI.t('dual_confirm'), { btnClass: 'warn' });
      if (!yes) return;
    }
    const { ok, data } = await DAUI.api(`./api/instances/${this.currentSlot}/start`, { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('msg_started') + (data.note || ''));
    await this.loadOverview();
  },

  async syncSlot() {
    const msg = document.getElementById('actMsg');
    const { ok, data } = await DAUI.api(`./api/instances/${this.currentSlot}/push`, { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('msg_synced') + (data.note || ''));
    await this.loadOverview();
  },

  async recreateSlot() {
    const msg = document.getElementById('actMsg');
    const { ok, data } = await DAUI.api(`./api/instances/${this.currentSlot}/recreate`, { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('msg_recreated') + (data.note || ''));
    await this.loadOverview();
  },

  async stopSlot() {
    const msg = document.getElementById('actMsg');
    const { ok, data } = await DAUI.api(`./api/instances/${this.currentSlot}/stop`, { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('msg_stopped'));
    await this.loadOverview();
  },

  async stopAll() {
    await DAUI.api('./api/presence/stop-all', { method: 'POST' });
    await this.loadOverview();
  },

  async loadImages() {
    const { ok, data } = await DAUI.api('./api/images');
    if (!ok) return;
    const box = document.getElementById('actImgGallery');
    if (!box) return;
    box.innerHTML = '';
    const imgs = data.images || [];
    if (imgs.length === 0) {
      const p = document.createElement('p');
      p.className = 'muted';
      p.textContent = DAUI.t('act_img_gallery_empty');
      box.appendChild(p);
      return;
    }
    imgs.forEach(img => {
      const tile = document.createElement('div');
      tile.className = 'img-tile';
      const elImg = document.createElement('img');
      elImg.src = this.proxyAssetURL(img.url);
      elImg.alt = 'img';
      const nm = document.createElement('div');
      nm.className = 'name';
      nm.textContent = `${img.orig_name || img.filename} (${img.width}x${img.height})`;
      const acts = document.createElement('div');
      acts.className = 'row-actions';
      acts.style.justifyContent = 'center';

      const bL = document.createElement('button');
      bL.type = 'button';
      bL.className = 'sec sm';
      bL.textContent = DAUI.t('sub_lib_set_large');
      bL.onclick = () => this.applyLibImg('large', img.filename, img.url);
      acts.appendChild(bL);

      const bS = document.createElement('button');
      bS.type = 'button';
      bS.className = 'sec sm';
      bS.textContent = DAUI.t('sub_lib_set_small');
      bS.onclick = () => this.applyLibImg('small', img.filename, img.url);
      acts.appendChild(bS);

      tile.appendChild(elImg);
      tile.appendChild(nm);
      tile.appendChild(acts);
      box.appendChild(tile);
    });
  },

  applyLibImg(kind, filename, url) {
    const inst = this.getInst();
    if (!inst) return;
    if (kind === 'large') {
      inst.large_image = filename;
      inst.large_image_url = url || ('/assets/png/' + filename);
    } else {
      inst.small_image = filename;
      inst.small_image_url = url || ('/assets/png/' + filename);
    }
    this.imgVer = Date.now();
    this.renderPreview();
    DAUI.showMsg(document.getElementById('actImgMsg'), DAUI.t('act_img_applied_save'));
  },

  clearImg(kind) {
    const inst = this.getInst();
    if (!inst) return;
    if (kind === 'large') {
      inst.large_image = '';
      inst.large_image_url = '';
    } else {
      inst.small_image = '';
      inst.small_image_url = '';
    }
    this.imgVer = Date.now();
    this.renderPreview();
    DAUI.showMsg(document.getElementById('actImgMsg'), DAUI.t('act_img_applied_save'));
  },

  async uploadImg(kind) {
    const msg = document.getElementById('actImgMsg');
    const inp = document.getElementById('actImgFile');
    const f = inp && inp.files[0];
    if (!f) return DAUI.showMsg(msg, DAUI.t('msg_pick_img'), true);
    const fd = new FormData();
    fd.append('file', f);
    const { ok, data } = await DAUI.api(
      `./api/upload/image?slot=${this.currentSlot}&kind=${kind}`,
      { method: 'POST', body: fd }
    );
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('upload_failed'), true);
    inp.value = '';
    const inst = this.getInst();
    if (inst && data.filename) {
      if (kind === 'large') {
        inst.large_image = data.filename;
        inst.large_image_url = data.url || ('/assets/png/' + data.filename);
      } else {
        inst.small_image = data.filename;
        inst.small_image_url = data.url || ('/assets/png/' + data.filename);
      }
    }
    this.imgVer = Date.now();
    this.renderPreview();
    if (data.manual_mode) {
      DAUI.showMsg(msg, DAUI.t('msg_img_manual') + data.full_url);
    } else {
      DAUI.showMsg(msg, data.synced ? DAUI.t('msg_img_synced') : DAUI.t('msg_img_applied'));
    }
    await this.loadImages();
  },
};

ActApp.init();
