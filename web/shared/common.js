// SPDX-License-Identifier: AGPL-3.0-or-later
(function () {
  const SUPPORTED = ['zh-TW', 'zh-CN', 'en'];
  const scriptSrc = (document.currentScript && document.currentScript.src) || '';
  const sharedBase = scriptSrc ? scriptSrc.replace(/\/common\.js(\?.*)?$/, '') : '/static/shared';

  const DAUI = {
    lang: 'zh-TW',
    dict: {},
    authToken: '', // 專供方案 B 記憶體短效 JWT 使用，絕不寫入 Cookie/localStorage

    detectLang() {
      let saved = '';
      try { saved = localStorage.getItem('daui_lang') || ''; } catch (_) {}
      if (SUPPORTED.includes(saved)) return saved;
      const nav = (navigator.language || 'zh-TW').toLowerCase();
      if (nav.startsWith('zh-cn') || nav.startsWith('zh-sg') || nav.includes('hans')) return 'zh-CN';
      if (nav.startsWith('zh')) return 'zh-TW';
      return 'en';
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
      document.querySelectorAll('select.lang-sel').forEach(s => { s.value = lang; });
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

    showMsg(el, text, isErr = false) {
      if (!el) return;
      if (!text) {
        el.textContent = '';
        el.className = 'msg';
        return;
      }
      el.textContent = text;
      el.className = 'msg ' + (isErr ? 'err' : 'ok');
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
          btn.textContent = this.t('copied', '已複製');
          setTimeout(() => { btn.textContent = old; }, 1300);
        }
      } catch (_) {
        alert(this.t('copy_fail', '複製失敗，請手動複製：') + text);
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
      const isExternal = url.startsWith('http://') || url.startsWith('https://');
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
      if (opts.json !== undefined) {
        headers['Content-Type'] = 'application/json';
        opts.body = JSON.stringify(opts.json);
        delete opts.json;
      }
      const res = await fetch(url, Object.assign({}, opts, { headers }));
      let data = {};
      const ct = res.headers.get('content-type') || '';
      if (ct.includes('application/json')) {
        try { data = await res.json(); } catch (_) {}
      }
      return { ok: res.ok, status: res.status, data };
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
      return `${d}d ${h}h ${m}m`;
    },
  };

  window.DAUI = DAUI;
})();

