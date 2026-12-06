// SPDX-License-Identifier: AGPL-3.0-or-later
const AdminApp = {
  authed: false,

  async init() {
    await DAUI.initI18n('langMount', () => {
      if (this.authed) {
        this.loadStats();
        this.loadUsers();
        this.loadDiscordCfg();
        this.load2FA();
      }
    });
    const { ok, data } = await DAUI.api('/api/auth/me');
    if (ok && data.role === 'admin') {
      this.authed = true;
      document.getElementById('loginBox').classList.add('hidden');
      document.getElementById('panelBox').classList.remove('hidden');
      document.getElementById('logoutBtn').classList.remove('hidden');
      await Promise.all([
        this.loadStats(),
        this.loadUsers(),
        this.loadDiscordCfg(),
        this.loadRootCfg(),
        this.loadPortal(),
        this.load2FA(),
        this.loadAuditLogs(),
      ]);
    }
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
    if (data.role !== 'admin') return DAUI.showMsg(msg, DAUI.t('admin_not_admin'), true);
    location.reload();
  },

  async logout() {
    await DAUI.api('/api/auth/logout', { method: 'POST' });
    location.reload();
  },

  switchTab(name, btn) {
    ['overview', 'users', 'discord', 'rootcfg', 'portal', 'security'].forEach(t => {
      document.getElementById('tab-' + t).classList.toggle('hidden', t !== name);
    });
    document.querySelectorAll('.tab').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    if (name === 'overview') this.loadStats();
    if (name === 'users') this.loadUsers();
    if (name === 'rootcfg') this.loadRootCfg();
    if (name === 'portal') this.loadPortal();
    if (name === 'security') { this.load2FA(); this.loadAuditLogs(); }
  },

  async loadStats() {
    const { ok, data } = await DAUI.api('/api/admin/stats');
    if (!ok) return;
    document.getElementById('verBadge').textContent = data.version;
    const rv = document.getElementById('repoVerText');
    if (rv) rv.textContent = data.version;
    const fv = document.getElementById('footerVer');
    if (fv) fv.textContent = data.version;
    const grid = document.getElementById('statsGrid');
    const items = [
      [DAUI.t('adm_stat_users'), data.total_users],
      [DAUI.t('adm_stat_bound'), data.bound_users],
      [DAUI.t('adm_stat_active'), data.active_instances],
      [DAUI.t('adm_stat_images'), data.total_images],
      [DAUI.t('adm_stat_schedules'), data.active_schedules],
      [DAUI.t('adm_stat_keysrc'), data.master_key_src],
      [DAUI.t('adm_stat_uptime'), DAUI.formatUptime(data.uptime_sec)],
      [DAUI.t('adm_stat_rules'), `${data.rule_a_enabled ? 'ON' : 'OFF'} / ${data.rule_b_enabled ? 'ON' : 'OFF'}`],
    ];
    grid.innerHTML = '';
    items.forEach(([k, v]) => {
      const div = document.createElement('div');
      div.className = 'stat-item';
      div.innerHTML = `<div class="stat-label"></div><div class="stat-val"></div>`;
      div.children[0].textContent = k;
      div.children[1].textContent = String(v);
      grid.appendChild(div);
    });

    const box = document.getElementById('quickUrls');
    box.innerHTML = '';
    [
      [DAUI.t('adm_url_admin'), `https://${data.domain}${data.admin_path}`, false],
      [DAUI.t('adm_url_public'), `https://${data.domain}/app`, true],
      [DAUI.t('adm_url_callback'), `https://${data.domain}/app/callback`, false],
      [DAUI.t('adm_url_ruleb'), `${data.domain}/activity`, false],
      [DAUI.t('adm_url_github'), 'https://github.com/sudo-brew-tea/DA-UI', true],
      [DAUI.t('adm_url_releases'), 'https://github.com/sudo-brew-tea/DA-UI/releases', true],
    ].forEach(([lbl, val, canOpen]) => {
      const row = document.createElement('div');
      row.style.margin = '6px 0';
      const span = document.createElement('span');
      span.className = 'muted';
      span.textContent = `${lbl}：`;
      const code = document.createElement('code');
      code.textContent = val;
      const b = document.createElement('button');
      b.className = 'sec sm';
      b.style.marginLeft = '6px';
      b.textContent = DAUI.t('copy');
      b.onclick = () => DAUI.copyText(val, b);
      row.appendChild(span);
      row.appendChild(code);
      row.appendChild(b);
      if (canOpen) {
        const a = document.createElement('a');
        a.className = 'btn sec sm';
        a.style.marginLeft = '4px';
        a.href = val;
        a.target = '_blank';
        a.rel = 'noopener noreferrer';
        a.textContent = DAUI.t('open_link');
        row.appendChild(a);
      }
      box.appendChild(row);
    });
  },

  async uploadDefaultImg() {
    const msg = document.getElementById('defImgMsg');
    const f = document.getElementById('adminImgFile').files[0];
    if (!f) return DAUI.showMsg(msg, DAUI.t('adm_defimg_pick'), true);
    const fd = new FormData();
    fd.append('file', f);
    const { ok, data } = await DAUI.api('/api/admin/upload/image', { method: 'POST', body: fd });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('upload_failed'), true);
    DAUI.showMsg(msg, DAUI.t('adm_defimg_ok') + data.url);
    document.getElementById('adminImgFile').value = '';
  },

  async loadUsers() {
    const { ok, data } = await DAUI.api('/api/admin/users');
    if (!ok) return;
    const tb = document.getElementById('userRows');
    tb.innerHTML = '';
    data.users.forEach(u => {
      const tr = document.createElement('tr');
      const subUrl = `https://${data.domain}/u/${u.slug}`;
      const pubUrl = `https://${data.domain}/app?u=${u.slug}`;
      tr.innerHTML = '<td></td><td></td><td></td><td></td><td></td><td></td>';
      tr.children[0].textContent = u.id;
      tr.children[1].textContent = `${u.username} (${u.role})${u.is_active ? '' : ' ' + DAUI.t('adm_user_disabled_tag')}${u.totp_enabled ? ' [2FA]' : ''}`;
      tr.children[2].textContent = u.slug;

      if (u.discord_username) {
        tr.children[3].textContent = `@${u.discord_username} | ${u.active_count}/${data.max_active_instances}`;
        const sub = document.createElement('div');
        sub.className = 'muted';
        sub.style.fontSize = '11px';
        sub.textContent = u.active_titles || u.slot1_title || '-';
        tr.children[3].appendChild(sub);
        if (u.last_error) {
          const sp = document.createElement('span');
          sp.className = 'sub-err';
          sp.title = u.last_error;
          sp.textContent = u.last_error;
          tr.children[3].appendChild(sp);
        }
      } else {
        tr.children[3].textContent = DAUI.t('adm_user_unbound');
      }

      const perms = document.createElement('div');
      perms.className = 'row-actions';
      if (u.role === 'admin') {
        const sp = document.createElement('span');
        sp.className = 'muted';
        sp.textContent = DAUI.t('adm_perm_admin_all');
        perms.appendChild(sp);
      } else {
        const b1 = document.createElement('button');
        b1.className = (u.allow_show_json ? 'on' : 'sec') + ' sm';
        b1.textContent = u.allow_show_json ? DAUI.t('adm_perm_src_on') : DAUI.t('adm_perm_src_off');
        b1.onclick = () => this.patchUser(u.id, { allow_show_json: !u.allow_show_json });
        perms.appendChild(b1);

        const b2 = document.createElement('button');
        b2.className = (u.allow_manual_json ? 'on' : 'sec') + ' sm';
        b2.textContent = u.allow_manual_json ? DAUI.t('adm_perm_man_on') : DAUI.t('adm_perm_man_off');
        b2.onclick = () => this.patchUser(u.id, { allow_manual_json: !u.allow_manual_json });
        perms.appendChild(b2);
      }
      tr.children[4].appendChild(perms);

      const act = document.createElement('div');
      act.className = 'row-actions';
      const a0 = document.createElement('a');
      a0.className = 'btn sec sm'; a0.href = subUrl; a0.target = '_blank'; a0.textContent = DAUI.t('adm_btn_enter_sub');
      act.appendChild(a0);

      const c1 = document.createElement('button');
      c1.className = 'sec sm'; c1.textContent = DAUI.t('adm_btn_copy_sub'); c1.onclick = () => DAUI.copyText(subUrl, c1);
      act.appendChild(c1);

      const c2 = document.createElement('button');
      c2.className = 'sec sm'; c2.textContent = DAUI.t('adm_btn_copy_pub'); c2.onclick = () => DAUI.copyText(pubUrl, c2);
      act.appendChild(c2);

      const bp = document.createElement('button');
      bp.className = 'sec sm'; bp.textContent = DAUI.t('adm_btn_chpass'); bp.onclick = () => this.changePassword(u.id, u.username);
      act.appendChild(bp);

      if (u.active_count > 0) {
        const bs = document.createElement('button');
        bs.className = 'sec sm'; bs.textContent = DAUI.t('adm_btn_force_stop'); bs.onclick = () => this.forceStop(u.id);
        act.appendChild(bs);
      }
      if (u.role !== 'admin') {
        const bt = document.createElement('button');
        bt.className = 'sec sm'; bt.textContent = u.is_active ? DAUI.t('disable') : DAUI.t('enable');
        bt.onclick = () => this.patchUser(u.id, { is_active: !u.is_active });
        act.appendChild(bt);

        const bd = document.createElement('button');
        bd.className = 'danger sm'; bd.textContent = DAUI.t('delete');
        bd.onclick = () => this.deleteUser(u.id, u.username);
        act.appendChild(bd);
      }
      tr.children[5].appendChild(act);
      tb.appendChild(tr);
    });
  },

  async createUser() {
    const msg = document.getElementById('createMsg');
    const body = {
      username: document.getElementById('nUser').value,
      password: document.getElementById('nPass').value,
      slug: document.getElementById('nSlug').value.trim(),
      allow_show_json: document.getElementById('nShowJson').checked,
      allow_manual_json: document.getElementById('nManualJson').checked,
    };
    const { ok, data } = await DAUI.api('/api/admin/users', { method: 'POST', json: body });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('adm_create_ok') + data.subpanel_url);
    ['nUser', 'nPass', 'nSlug'].forEach(id => { document.getElementById(id).value = ''; });
    document.getElementById('nShowJson').checked = false;
    document.getElementById('nManualJson').checked = false;
    this.loadUsers();
  },

  async patchUser(id, payload) {
    const msg = document.getElementById('listMsg');
    const { ok, data } = await DAUI.api('/api/admin/users/' + id, { method: 'PATCH', json: payload });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    DAUI.showMsg(msg, DAUI.t('adm_patch_ok'));
    this.loadUsers();
  },

  async changePassword(id, username) {
    const pw = prompt(DAUI.t('adm_chpass_prompt').replace('{user}', username));
    if (!pw) return;
    await this.patchUser(id, { password: pw });
  },

  async forceStop(id) {
    await DAUI.api(`/api/admin/users/${id}/stop-presence`, { method: 'POST' });
    this.loadUsers();
  },

  async deleteUser(id, username) {
    if (!confirm(DAUI.t('adm_del_user_confirm').replace('{user}', username))) return;
    await DAUI.api('/api/admin/users/' + id, { method: 'DELETE' });
    this.loadUsers();
  },

  async loadDiscordCfg() {
    const { ok, data } = await DAUI.api('/api/admin/discord-config');
    if (!ok) return;
    document.getElementById('dcRuleA').checked = !!data.rule_a_enabled;
    document.getElementById('dcRuleB').checked = !!data.rule_b_enabled;
    document.getElementById('dcClientId').value = data.client_id || '';
    document.getElementById('dcClientSecret').value = '';
    document.getElementById('dcSecretHint').textContent = data.has_client_secret ? DAUI.t('set_status') : DAUI.t('unset_status');
    document.getElementById('dcScope').value = data.oauth_scope || 'openid sdk.social_layer_presence';
    document.getElementById('dcInterval').value = data.keepalive_interval_sec || 120;

    const box = document.getElementById('dcUrlBox');
    box.innerHTML = '';
    [
      ['OAuth2 Redirect URI', data.redirect_uri],
      ['Connection Entrypoint URL', data.entrypoint_url],
      [DAUI.t('adm_url_ruleb') + ' (/)', data.rule_b_mapping_target],
    ].forEach(([lbl, val]) => {
      const div = document.createElement('div');
      div.style.margin = '5px 0';
      const span = document.createElement('span');
      span.className = 'muted';
      span.textContent = `${lbl}：`;
      const code = document.createElement('code');
      code.textContent = val;
      const b = document.createElement('button');
      b.className = 'sec sm'; b.style.marginLeft = '6px'; b.textContent = DAUI.t('copy');
      b.onclick = () => DAUI.copyText(val, b);
      div.appendChild(span);
      div.appendChild(code);
      div.appendChild(b);
      box.appendChild(div);
    });
  },

  async saveDiscordCfg() {
    const msg = document.getElementById('dcMsg');
    const body = {
      rule_a_enabled: document.getElementById('dcRuleA').checked,
      rule_b_enabled: document.getElementById('dcRuleB').checked,
      client_id: document.getElementById('dcClientId').value.trim(),
      oauth_scope: document.getElementById('dcScope').value.trim(),
      keepalive_interval_sec: parseInt(document.getElementById('dcInterval').value || '120', 10),
    };
    const sec = document.getElementById('dcClientSecret').value.trim();
    if (sec) body.client_secret = sec;
    const { ok, data } = await DAUI.api('/api/admin/discord-config', { method: 'PUT', json: body });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('save_failed'), true);
    document.getElementById('dcClientSecret').value = '';
    document.getElementById('dcSecretHint').textContent = data.has_client_secret ? DAUI.t('set_status') : DAUI.t('unset_status');
    DAUI.showMsg(msg, DAUI.t('adm_dc_save_ok'));
  },

  async loadRootCfg() {
    const { ok, data } = await DAUI.api('/api/admin/root-config');
    if (!ok) return;
    document.getElementById('cfgPath').textContent = data.path;
    document.getElementById('cfgText').value = data.content;
    document.getElementById('rollbackBtn').classList.toggle('hidden', !data.has_backup);
  },

  async saveRootCfg() {
    const msg = document.getElementById('cfgMsg');
    const { ok, data } = await DAUI.api('/api/admin/root-config', {
      method: 'PUT',
      json: { content: document.getElementById('cfgText').value },
    });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('save_failed'), true);
    DAUI.showMsg(msg, DAUI.t('adm_rootcfg_saved') + data.admin_path);
    document.getElementById('rollbackBtn').classList.toggle('hidden', !data.has_backup);
  },

  async rollbackRootCfg() {
    if (!confirm(DAUI.t('adm_rootcfg_rollback_confirm'))) return;
    const msg = document.getElementById('cfgMsg');
    const { ok, data } = await DAUI.api('/api/admin/root-config/rollback', { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    document.getElementById('cfgText').value = data.content;
    DAUI.showMsg(msg, DAUI.t('adm_rootcfg_rollback_ok'));
  },

  async loadPortal() {
    const { ok, data } = await DAUI.api('/api/admin/portal');
    if (!ok) return;
    document.getElementById('portalPath').textContent = data.path;
    document.getElementById('portalText').value = data.content;
  },

  async savePortal() {
    const msg = document.getElementById('portalMsg');
    const { ok, data } = await DAUI.api('/api/admin/portal', {
      method: 'PUT',
      json: { content: document.getElementById('portalText').value },
    });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('save_failed'), true);
    DAUI.showMsg(msg, DAUI.t('adm_portal_saved'));
  },

  async resetPortal() {
    if (!confirm(DAUI.t('adm_portal_reset_confirm'))) return;
    const msg = document.getElementById('portalMsg');
    const { ok, data } = await DAUI.api('/api/admin/portal/reset', { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    document.getElementById('portalText').value = data.content;
    DAUI.showMsg(msg, DAUI.t('adm_portal_reset_ok'));
  },

  async load2FA() {
    const { ok, data } = await DAUI.api('/api/admin/2fa/status');
    if (!ok) return;
    const enabled = !!data.totp_enabled;
    document.getElementById('totpStateText').textContent = enabled ? DAUI.t('enabled') : DAUI.t('disabled');
    document.getElementById('totpEnableArea').classList.toggle('hidden', enabled);
    document.getElementById('totpDisableArea').classList.toggle('hidden', !enabled);
  },

  async setup2FA() {
    const msg = document.getElementById('totpMsg');
    const { ok, data } = await DAUI.api('/api/admin/2fa/setup', { method: 'POST' });
    if (!ok) return DAUI.showMsg(msg, data.detail || DAUI.t('action_failed'), true);
    document.getElementById('totpSecretVal').textContent = data.secret;
    document.getElementById('totpUriVal').textContent = data.otpauth_uri;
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
    this.load2FA();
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
    this.load2FA();
  },

  async loadAuditLogs() {
    const { ok, data } = await DAUI.api('/api/admin/audit-logs?limit=100');
    if (!ok) return;
    const tb = document.getElementById('auditRows');
    tb.innerHTML = '';
    (data.logs || []).forEach(l => {
      const tr = document.createElement('tr');
      tr.innerHTML = '<td></td><td></td><td></td><td></td><td></td><td></td>';
      tr.children[0].textContent = l.created_at;
      tr.children[1].textContent = l.actor_username;
      tr.children[2].textContent = l.action;
      tr.children[3].textContent = l.target;
      tr.children[4].textContent = l.detail;
      tr.children[5].textContent = l.ip;
      tb.appendChild(tr);
    });
  },
};

AdminApp.init();
