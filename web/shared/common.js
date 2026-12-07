// SPDX-License-Identifier: AGPL-3.0-or-later
(function () {
  const SUPPORTED = ['zh-TW', 'zh-CN', 'en'];
  const scriptSrc = (document.currentScript && document.currentScript.src) || '';
  const sharedBase = scriptSrc ? scriptSrc.replace(/\/common\.js(\?.*)?$/, '') : '/static/shared';

  const DAUI = {
    lang: 'zh-TW',
    dict: {},
    authToken: '', // 專供方案 B 記憶體短效 JWT 使用，絕不寫入 Cookie/localStorage
    _modalResolve: null,

    detectLang() {
      let saved = '';
      try { saved = localStorage.getItem('daui_lang') || ''; } catch (_) {}
      if (SUPPORTED.includes(saved)) return saved;
      const nav = (navigator.language || 'zh-TW').toLowerCase();
      if (nav.startsWith('zh-cn') || nav.startsWith('zh-sg') || nav.includes('hans')) return 'zh-CN';
      if (nav.startsWith('zh')) return 'zh-TW';
      return 'en';
    },

    defaultViewMode(storageKey) {
      if (storageKey) {
        try {
          const saved = localStorage.getItem(storageKey);
          if (saved === 'desktop' || saved === 'mobile') return saved;
        } catch (_) {}
      }
      return window.innerWidth >= 768 ? 'desktop' : 'mobile';
    },

    async loadLang(lang) {
      if (!SUPPORTED.includes(lang)) lang = 'zh-TW';
      this.lang = lang;
      try { localStorage.setItem('daui_lang', lang); } catch (_) {}
      try {
        const res = await fetch(`${sharedBase}/i18n/${lang}.json`, { cache: 'no-cache' });
        if (res.ok) this.dict = await res.json();
      } catch (_) {}
      document.documentElement.lang = lang;
      this.applyI18n();
      document.querySelectorAll('select[data-daui-lang="1"]').forEach(s => { s.value = lang; });
    },

    t(key, fallback) {
      return (this.dict && this.dict[key]) || fallback || key;
    },

    applyI18n(root = document) {
      root.querySelectorAll('[data-i18n]').forEach(el => {
        const k = el.getAttribute('data-i18n');
        if (this.dict[k]) el.textContent = this.dict[k];
      });
      root.querySelectorAll('[data-i18n-ph]').forEach(el => {
        const k = el.getAttribute('data-i18n-ph');
        if (this.dict[k]) el.setAttribute('placeholder', this.dict[k]);
      });
    },

    mountLangSelect(containerId, onChange) {
      const el = document.getElementById(containerId);
      if (!el) return;
      el.innerHTML = '';
      const sel = document.createElement('select');
      sel.className = 'lang-sel';
      sel.dataset.dauiLang = '1';
      [
        ['zh-TW', '繁體中文'],
        ['zh-CN', '简体中文'],
        ['en', 'English'],
      ].forEach(([code, label]) => {
        const opt = document.createElement('option');
        opt.value = code;
        opt.textContent = label;
        sel.appendChild(opt);
      });
      sel.value = this.lang;
      sel.onchange = async () => {
        await this.loadLang(sel.value);
        if (typeof onChange === 'function') onChange(sel.value);
      };
      el.appendChild(sel);
    },

    async initI18n(containerId, onChange) {
      await this.loadLang(this.detectLang());
      if (containerId) this.mountLangSelect(containerId, onChange);
    },

    toast(text, type = 'ok', ms = 3200) {
      if (!text) return;
      let box = document.getElementById('toastBox');
      if (!box) {
        box = document.createElement('div');
        box.id = 'toastBox';
        document.body.appendChild(box);
      }
      const d = document.createElement('div');
      d.className = `toast ${type}`;
      d.textContent = text;
      box.appendChild(d);
      setTimeout(() => { d.remove(); }, ms);
    },

    showMsg(el, text, isErr = false) {
      if (el) {
        if (!text) {
          el.textContent = '';
          el.className = 'msg';
          return;
        }
        el.textContent = text;
        el.className = 'msg ' + (isErr ? 'err' : 'ok');
      }
      if (text) {
        this.toast(text, isErr ? 'err' : 'ok');
      }
    },

    _ensureModalDom() {
      let ov = document.getElementById('dauiModalOverlay');
      if (!ov) {
        ov = document.createElement('div');
        ov.id = 'dauiModalOverlay';
        ov.className = 'modal-overlay hidden';
        ov.innerHTML = `
          <div class="modal-card" role="dialog" aria-modal="true">
            <div class="flex items-center justify-between mb-2">
              <strong id="dauiModalTitle" style="font-size:15.5px"></strong>
              <button type="button" class="sec xs" id="dauiModalCloseBtn">✕</button>
            </div>
            <div id="dauiModalBody"></div>
          </div>`;
        ov.addEventListener('click', e => {
          if (e.target === ov) this.closeModal(false);
        });
        document.body.appendChild(ov);
        document.getElementById('dauiModalCloseBtn').onclick = () => this.closeModal(false);
      }
      return ov;
    },

    openModal(title, contentNodeOrHtml) {
      const ov = this._ensureModalDom();
      document.getElementById('dauiModalTitle').textContent = title || '';
      const body = document.getElementById('dauiModalBody');
      body.innerHTML = '';
      if (typeof contentNodeOrHtml === 'string') {
        body.innerHTML = contentNodeOrHtml;
      } else if (contentNodeOrHtml instanceof Node) {
        body.appendChild(contentNodeOrHtml);
      }
      ov.classList.remove('hidden');
    },

    closeModal(result = false) {
      const ov = document.getElementById('dauiModalOverlay');
      if (ov) ov.classList.add('hidden');
      if (this._modalResolve) {
        const fn = this._modalResolve;
        this._modalResolve = null;
        fn(result);
      }
    },

    confirm(title, desc, opts = {}) {
      const wrap = document.createElement('div');
      const p = document.createElement('p');
      p.className = 'muted';
      p.style.cssText = 'margin:0 0 16px;font-size:13.5px;color:#cbd5e1;line-height:1.55';
      p.textContent = desc || '';
      wrap.appendChild(p);

      const row = document.createElement('div');
      row.className = 'flex justify-between gap-2';
      const bCancel = document.createElement('button');
      bCancel.type = 'button';
      bCancel.className = 'sec w-full';
      bCancel.textContent = opts.cancelText || this.t('cancel', 'Cancel');
      bCancel.onclick = () => this.closeModal(false);

      const bOk = document.createElement('button');
      bOk.type = 'button';
      bOk.className = (opts.btnClass || 'warn') + ' w-full';
      bOk.textContent = opts.confirmText || this.t('confirm', 'Confirm');
      bOk.onclick = () => this.closeModal(true);

      row.appendChild(bCancel);
      row.appendChild(bOk);
      wrap.appendChild(row);

      this.openModal(title || this.t('confirm', 'Confirm'), wrap);
      return new Promise(resolve => {
        this._modalResolve = resolve;
      });
    },

    async copyText(text, btn) {
      try {
        if (navigator.clipboard && window.isSecureContext) {
          await navigator.clipboard.writeText(text);
        } else {
          const ta = document.createElement('textarea');
          ta.value = text;
          ta.style.position = 'fixed';
          ta.style.opacity = '0';
          document.body.appendChild(ta);
          ta.select();
          document.execCommand('copy');
          document.body.removeChild(ta);
        }
        if (btn) {
          const old = btn.textContent;
          btn.textContent = this.t('copied', 'Copied');
          setTimeout(() => { btn.textContent = old; }, 1300);
        }
        this.toast(this.t('copied', 'Copied'), 'ok', 1800);
      } catch (_) {
        this.toast(this.t('copy_fail', 'Copy failed, please copy manually: ') + text, 'err', 4500);
      }
    },

    setImgIfChanged(imgEl, url, versionTag) {
      if (!imgEl) return;
      if (!url) {
        imgEl.dataset.src = '';
        imgEl.classList.add('hidden');
        return;
      }
      const sep = url.includes('?') ? '&' : '?';
      const isExternal = url.startsWith('http://') || url.startsWith('https://') || url.startsWith('data:');
      const finalURL = isExternal ? url : `${url}${sep}v=${versionTag}`;
      if (imgEl.dataset.src !== finalURL) {
        imgEl.dataset.src = finalURL;
        imgEl.src = finalURL;
      }
      imgEl.classList.remove('hidden');
    },

    async api(url, opts = {}) {
      const headers = Object.assign({}, opts.headers || {});
      if (this.authToken) {
        headers['Authorization'] = 'Bearer ' + this.authToken;
      }
      const fetchOpts = Object.assign({}, opts);
      if (fetchOpts.json !== undefined) {
        headers['Content-Type'] = 'application/json';
        fetchOpts.body = JSON.stringify(fetchOpts.json);
        delete fetchOpts.json;
      }
      try {
        const res = await fetch(url, Object.assign({}, fetchOpts, { headers }));
        let data = {};
        const ct = res.headers.get('content-type') || '';
        if (ct.includes('application/json')) {
          try { data = await res.json(); } catch (_) {}
        }
        return { ok: res.ok, status: res.status, data };
      } catch (err) {
        return { ok: false, status: 0, data: { detail: 'Network error: ' + (err && err.message ? err.message : String(err)) } };
      }
    },

    epochToLocalInput(sec) {
      if (!sec || sec <= 0) return '';
      const d = new Date(sec * 1000);
      const pad = n => String(n).padStart(2, '0');
      return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
    },

    localInputToEpoch(val) {
      if (!val) return 0;
      const ms = new Date(val).getTime();
      return Number.isFinite(ms) ? Math.floor(ms / 1000) : 0;
    },

    formatUptime(sec) {
      sec = Math.max(0, Number(sec) || 0);
      const d = Math.floor(sec / 86400);
      const h = Math.floor((sec % 86400) / 3600);
      const m = Math.floor((sec % 3600) / 60);
      const s = sec % 60;
      return `${d}d ${h}h ${m}m ${String(s).padStart(2, '0')}s`;
    },

    esc(s) {
      return String(s == null ? '' : s).replace(/[&<>"']/g, m => ({
        '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
      }[m]));
    },

    escAttr(s) {
      return this.esc(s);
    },
  };

  window.DAUI = DAUI;
})();
