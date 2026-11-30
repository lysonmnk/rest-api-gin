let isRegisterMode = false;
let csrfToken = '';
let csrfFetchPromise = null;

async function ensureCsrfToken(forceRefresh = false) {
  if (!forceRefresh && csrfToken) return csrfToken;
  if (forceRefresh || !csrfFetchPromise) {
    csrfFetchPromise = fetch('/api/csrf', {
      method: 'GET',
      credentials: 'same-origin',
      cache: 'no-store'
    })
      .then(async (res) => {
        if (!res.ok) throw new Error('Gagal memperoleh token keamanan');
        const payload = await res.json().catch(() => ({}));
        const tok = payload.csrf_token || (payload.data && payload.data.csrf_token) || '';
        if (!tok) throw new Error('Token CSRF tidak tersedia');
        csrfToken = tok;
        return tok;
      })
      .finally(() => {
        csrfFetchPromise = null;
      });
  }
  return csrfFetchPromise;
}

ensureCsrfToken().catch(() => {});

    const mascotStage = document.getElementById('mascotStage');
    const mascotFrame = document.getElementById('mascotFrame');
    const mascotTitle = document.getElementById('mascotTitle');
    const mascotDesc = document.getElementById('mascotDesc');
    const usernameInput = document.getElementById('username');
    const passwordInput = document.getElementById('password');

    function setMascotState(state, title, desc) {
      mascotStage.classList.remove('is-hiding', 'is-peeking', 'is-happy', 'is-confused');
      if (state) mascotStage.classList.add(state);
      if (title) mascotTitle.textContent = title;
      if (desc) mascotDesc.textContent = desc;
    }

    function waveMascot() {
      mascotStage.classList.remove('is-waving');
      void mascotStage.offsetWidth;
      mascotStage.classList.add('is-waving');
      setMascotState('', 'Halo! Siap Membaca?', 'Ketik username & password untuk membuka katalog bukumu.');
    }

    mascotStage.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        waveMascot();
      }
    });

    function updateEyesFollow(val) {
      const shift = Math.max(-3.5, Math.min(3.5, ((val.length % 16) - 6) * 0.45));
      mascotFrame.style.setProperty('--look-x', shift.toFixed(1) + 'px');
      mascotFrame.style.setProperty('--look-y', '1.2px');
    }

    usernameInput.addEventListener('focus', () => {
      updateEyesFollow(usernameInput.value);
      setMascotState('', 'Mengenali Akun...', 'Aku mengikuti ketikanmu — isi nama pengguna terdaftar.');
    });
    usernameInput.addEventListener('input', () => updateEyesFollow(usernameInput.value));
    usernameInput.addEventListener('blur', () => {
      mascotFrame.style.setProperty('--look-x', '0px');
      mascotFrame.style.setProperty('--look-y', '0px');
    });

    function syncPasswordPrivacyState() {
      if (passwordInput.type === 'text') {
        setMascotState('is-peeking', 'Mode Intip Aktif', 'Satu mata mengintip — klik ikon mata lagi untuk menyembunyikan.');
      } else {
        setMascotState('is-hiding', 'Mata Tertutup Rapat', 'Privasi aman — aku tidak melihat password yang kamu ketik.');
      }
    }

    passwordInput.addEventListener('focus', syncPasswordPrivacyState);
    passwordInput.addEventListener('blur', () => {
      setMascotState('', 'Pustakawan Siaga', 'Siap menemani masuk — aku otomatis menutup mata saat password diketik.');
    });

    function togglePassword() {
      passwordInput.type = passwordInput.type === 'password' ? 'text' : 'password';
      passwordInput.focus();
      syncPasswordPrivacyState();
    }

    function showAlert(msg, isSuccess = false) {
      const alertBox = document.getElementById('errorAlert');
      alertBox.className = isSuccess ? 'alert-error alert-success' : 'alert-error';
      document.getElementById('errorMessage').innerText = msg;
      alertBox.style.display = 'flex';
    }

    function toggleAuthMode(forceLogin) {
      isRegisterMode = typeof forceLogin === 'boolean' ? !forceLogin : !isRegisterMode;
      document.getElementById('fullNameGroup').style.display = isRegisterMode ? 'block' : 'none';
      document.getElementById('formHeading').innerText = isRegisterMode ? 'Buat Akun Baru' : 'Masuk ke Katalog';
      document.getElementById('formSubheading').innerText = isRegisterMode
        ? 'Daftar cepat untuk mengelola koleksi dan bookmark.'
        : 'Gunakan akun terdaftar atau daftar akun baru.';
      document.getElementById('loginBtn').innerText = isRegisterMode ? 'Daftar Akun Baru' : 'Masuk ke Sistem';
      document.getElementById('modePrompt').innerText = isRegisterMode ? 'Sudah punya akun?' : 'Belum punya akun?';
      document.getElementById('modeToggleBtn').innerText = isRegisterMode ? 'Masuk di sini' : 'Daftar di sini';
      document.getElementById('errorAlert').style.display = 'none';
      passwordInput.autocomplete = isRegisterMode ? 'new-password' : 'current-password';
    }

    document.getElementById('loginForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const errorAlert = document.getElementById('errorAlert');
      const loginBtn = document.getElementById('loginBtn');

      const username = document.getElementById('username').value.trim();
      const password = document.getElementById('password').value;
      const full_name = document.getElementById('fullName').value.trim();

      if (!username || !password) {
        showAlert('Username dan password wajib diisi');
        return;
      }

      errorAlert.style.display = 'none';
      loginBtn.disabled = true;
      loginBtn.innerText = isRegisterMode ? 'Mendaftarkan...' : 'Memverifikasi...';

      const endpoint = isRegisterMode ? '/api/register' : '/api/login';
      const payload = isRegisterMode ? { username, password, full_name } : { username, password };

      try {
        const postWithCsrf = async (forceRefresh = false) => {
          const token = await ensureCsrfToken(forceRefresh);
          return fetch(endpoint, {
            method: 'POST',
            credentials: 'same-origin',
            headers: {
              'Content-Type': 'application/json',
              'X-CSRF-Token': token
            },
            body: JSON.stringify(payload)
          });
        };

        let response = await postWithCsrf(false);
        if (response.status === 403) {
          response = await postWithCsrf(true);
        }

        const data = await response.json();

        if (response.ok && data.status === 'success') {
          if (isRegisterMode) {
            toggleAuthMode(true);
            document.getElementById('username').value = username;
            document.getElementById('password').value = '';
            loginBtn.disabled = false;
            showAlert('Registrasi berhasil! Silakan masuk dengan akun baru Anda.', true);
            return;
          }
          if (data.csrf_token) {
            csrfToken = data.csrf_token;
          }
          if (data.data) {
            localStorage.setItem('user_profile', JSON.stringify(data.data));
          }

          setMascotState('is-happy', 'Berhasil Masuk!', 'Membuka ruang kerja katalog Gin Books...');
          loginBtn.innerText = 'Berhasil! Mengalihkan...';
          setTimeout(() => {
            window.location.href = '/';
          }, 300);
        } else {
          setMascotState('is-confused', 'Ups, Periksa Lagi', 'Username atau password belum cocok — coba periksa kembali.');
          showAlert(data.message || (isRegisterMode ? 'Registrasi gagal' : 'Username atau password salah'));
          loginBtn.disabled = false;
          loginBtn.innerText = isRegisterMode ? 'Daftar Akun Baru' : 'Masuk ke Sistem';
        }
      } catch (err) {
        showAlert('Gagal terhubung ke server. Pastikan backend aktif.');
        loginBtn.disabled = false;
        loginBtn.innerText = isRegisterMode ? 'Daftar Akun Baru' : 'Masuk ke Sistem';
      }
    });

    (function initShowcaseDeckAndParallax() {
      const pane = document.querySelector('.showcase-pane');
      const deck = document.getElementById('loginCardDeck');
      const dots = Array.from(document.querySelectorAll('#loginDeckDots .deck-dot'));
      const cards = deck ? Array.from(deck.querySelectorAll('.deck-card')) : [];
      const supportsFineHover = window.matchMedia('(hover: hover) and (pointer: fine)').matches;
      const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;

      let activeIdx = 0;
      const syncDeck = () => {
        const total = cards.length;
        cards.forEach((card, i) => {
          const pos = (i - activeIdx + total) % total;
          card.setAttribute('data-pos', String(pos));
          if (pos !== 0) {
            card.style.setProperty('--rx', '0deg');
            card.style.setProperty('--ry', '0deg');
          }
        });
        dots.forEach((dot, i) => dot.classList.toggle('is-active', i === activeIdx));
      };

      const stepDeck = (delta) => {
        if (!cards.length) return;
        activeIdx = (activeIdx + delta + cards.length) % cards.length;
        syncDeck();
      };

      let swipeStartX = 0;
      let swiped = false;
      deck?.addEventListener('pointerdown', (e) => {
        swipeStartX = e.clientX;
        swiped = false;
      });
      deck?.addEventListener('pointermove', (e) => {
        if (swipeStartX && Math.abs(e.clientX - swipeStartX) > 36) swiped = true;
      });
      deck?.addEventListener('pointerup', (e) => {
        if (swiped) {
          stepDeck(e.clientX - swipeStartX < 0 ? 1 : -1);
          swipeStartX = 0;
          return;
        }
        swipeStartX = 0;
        const card = e.target.closest('.deck-card');
        if (!card) return;
        const idx = Number(card.dataset.idx);
        if (idx === activeIdx) stepDeck(1);
        else { activeIdx = idx; syncDeck(); }
      });

      cards.forEach((card) => {
        card.addEventListener('keydown', (e) => {
          if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); stepDeck(1); }
          else if (e.key === 'ArrowRight') { e.preventDefault(); stepDeck(1); }
          else if (e.key === 'ArrowLeft') { e.preventDefault(); stepDeck(-1); }
        });
        if (supportsFineHover && !reduced) {
          card.addEventListener('pointermove', (e) => {
            if (card.getAttribute('data-pos') !== '0') return;
            const cr = card.getBoundingClientRect();
            const nx = ((e.clientX - cr.left) / Math.max(1, cr.width)) - 0.5;
            const ny = ((e.clientY - cr.top) / Math.max(1, cr.height)) - 0.5;
            card.style.setProperty('--rx', (ny * -10).toFixed(2) + 'deg');
            card.style.setProperty('--ry', (nx * 10).toFixed(2) + 'deg');
            card.style.setProperty('--mx', (e.clientX - cr.left).toFixed(1) + 'px');
            card.style.setProperty('--my', (e.clientY - cr.top).toFixed(1) + 'px');
          });
          card.addEventListener('pointerleave', () => {
            card.style.setProperty('--rx', '0deg');
            card.style.setProperty('--ry', '0deg');
          });
        }
      });

      dots.forEach((dot) => {
        dot.addEventListener('click', () => {
          activeIdx = Number(dot.dataset.dot) || 0;
          syncDeck();
        });
      });

      if (!pane || !supportsFineHover || reduced) return;
      let rafId = null;
      let targetX = 0;
      let targetY = 0;
      pane.addEventListener('pointermove', (e) => {
        const rect = pane.getBoundingClientRect();
        targetX = (((e.clientX - rect.left) / rect.width) - 0.5) * 18;
        targetY = (((e.clientY - rect.top) / rect.height) - 0.5) * 16;
        if (!rafId) {
          rafId = requestAnimationFrame(() => {
            pane.style.setProperty('--px', targetX.toFixed(2) + 'px');
            pane.style.setProperty('--py', targetY.toFixed(2) + 'px');
            rafId = null;
          });
        }
      });
      pane.addEventListener('pointerleave', () => {
        pane.style.setProperty('--px', '0px');
        pane.style.setProperty('--py', '0px');
      });
    })();

    (function initLoginTextLoop() {
      const root = document.getElementById('loginTextLoop');
      const svg = document.getElementById('loginTextLoopSvg');
      const mainGroup = document.getElementById('loginLoopMainGroup');
      const crossGroup = document.getElementById('loginLoopCrossGroup');
      const shadowGroup = document.getElementById('loginLoopShadowGroup');
      const maskGroup = document.getElementById('loginLoopMaskGroup');
      const pathEl = document.getElementById('loginLoopPath');
      const crossPathEl = document.getElementById('loginLoopCrossPath');
      const shadowPathEl = document.getElementById('loginLoopShadowPath');
      const maskPathEl = document.getElementById('loginLoopMaskPath');
      const measureEl = document.getElementById('loginLoopMeasure');
      const head = document.getElementById('loginLoopHead');
      const tail = document.getElementById('loginLoopTail');
      const crossHead = document.getElementById('loginLoopCrossHead');
      const crossTail = document.getElementById('loginLoopCrossTail');
      if (!root || !svg || !pathEl || !crossPathEl || !measureEl || !head || !tail || !crossHead || !crossTail) return;

      const VIEW_W = 1200;
      const VIEW_H = 420;
      const CX = VIEW_W / 2;
      const CY = VIEW_H / 2;
      const EDGE_PAD = 6;
      const RIBBON_W = 96;
      const CURVINESS = 90;
      const CROSS_ANGLE = 14;
      const SPEED = 90;
      const MAX_FLING = 2600;
      const UNIT = 'GIN BOOKS\u00A0✦\u00A0';

      const room = Math.max(20, CY - RIBBON_W / 2 - EDGE_PAD);
      const amp = Math.min(CURVINESS * 1.45, room * 1.55);
      const waveD = (flip) => {
        const a = amp * flip;
        return `M -320 ${CY} Q -160 ${CY - a} 0 ${CY} T 320 ${CY} T 640 ${CY} T 960 ${CY} T 1280 ${CY} T ${VIEW_W + 320} ${CY}`;
      };
      const mainD = waveD(1);
      const crossD = waveD(-1);
      pathEl.setAttribute('d', mainD);
      shadowPathEl?.setAttribute('d', mainD);
      crossPathEl.setAttribute('d', crossD);
      maskPathEl?.setAttribute('d', crossD);

      const half = CROSS_ANGLE / 2;
      const mainAngle = half;
      const mainRot = `rotate(${mainAngle} ${CX} ${CY})`;
      const crossRot = `rotate(${-half} ${CX} ${CY})`;
      mainGroup?.setAttribute('transform', mainRot);
      shadowGroup?.setAttribute('transform', mainRot);
      crossGroup?.setAttribute('transform', crossRot);
      maskGroup?.setAttribute('transform', crossRot);
      measureEl.textContent = UNIT;

      let pathLength = 0;
      let crossLength = 0;
      let progress = 0;
      const wrap = (v, len) => ((v % len) + len) % len;
      const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));

      const applyOffsets = (travel) => {
        if (!pathLength) return;
        const offset = wrap(travel, pathLength);
        progress = offset / pathLength;
        head.setAttribute('startOffset', String(offset));
        tail.setAttribute('startOffset', String(offset - pathLength));
        if (crossLength > 0) {
          const crossOffset = wrap(-travel, crossLength);
          crossHead.setAttribute('startOffset', String(crossOffset));
          crossTail.setAttribute('startOffset', String(crossOffset - crossLength));
        }
      };

      const measure = () => {
        let len = 0;
        let cLen = 0;
        let unitW = 0;
        try {
          len = pathEl.getTotalLength();
          cLen = crossPathEl.getTotalLength();
          unitW = measureEl.getComputedTextLength();
        } catch {
          return;
        }
        if (!len) return;
        const reps = unitW > 0 ? Math.max(1, Math.round(len / unitW)) : 1;
        const cReps = unitW > 0 ? Math.max(1, Math.round(cLen / unitW)) : 1;
        pathLength = len;
        crossLength = cLen;
        [[head, tail, UNIT.repeat(reps), len], [crossHead, crossTail, UNIT.repeat(cReps), cLen]].forEach(([a, b, txt, fit]) => {
          [a, b].forEach((tp) => {
            tp.textContent = txt;
            const parent = tp.parentElement;
            if (parent) {
              parent.setAttribute('textLength', String(fit));
              parent.setAttribute('lengthAdjust', 'spacing');
            }
          });
        });
        applyOffsets(progress * len);
      };

      measure();
      document.fonts?.ready?.then(measure).catch(() => {});

      const reduced = window.matchMedia?.('(prefers-reduced-motion: reduce)')?.matches ?? false;
      const base = reduced ? 0 : SPEED;
      let hoverScale = 1;
      let hoverTarget = 1;
      let fling = 0;
      let dragging = false;
      let pointerId = null;
      let lastX = 0;
      let lastY = 0;
      let lastT = 0;
      let dragVel = 0;
      let rafId = 0;
      let lastTime = performance.now();
      let visible = true;
      const angleRad = (mainAngle * Math.PI) / 180;

      const tick = (now) => {
        rafId = 0;
        if (!dragging) {
          const dt = Math.min(0.05, Math.max(0.001, (now - lastTime) / 1000));
          lastTime = now;
          fling *= Math.exp(-dt / 0.55);
          const tau = hoverTarget < hoverScale ? 0.22 : 0.35;
          hoverScale += (hoverTarget - hoverScale) * (1 - Math.exp(-dt / tau));
          const v = base * hoverScale + fling;
          if (Math.abs(v) >= 0.01 && pathLength > 0) {
            applyOffsets(progress * pathLength + v * dt);
          }
          if (visible && (!reduced || Math.abs(fling) > 0.5)) {
            rafId = requestAnimationFrame(tick);
          }
        }
      };

      const start = () => {
        if (rafId || !visible || (reduced && Math.abs(fling) < 0.5)) return;
        lastTime = performance.now();
        rafId = requestAnimationFrame(tick);
      };

      const stop = () => {
        if (!rafId) return;
        cancelAnimationFrame(rafId);
        rafId = 0;
      };

      root.addEventListener('pointerenter', (e) => {
        if (e.pointerType !== 'touch') {
          hoverTarget = 0;
          start();
        }
      });
      root.addEventListener('pointerleave', () => {
        hoverTarget = 1;
        start();
      });
      root.addEventListener('pointerdown', (e) => {
        if (e.pointerType === 'mouse' && e.button !== 0) return;
        dragging = true;
        pointerId = e.pointerId;
        root.setPointerCapture?.(e.pointerId);
        lastX = e.clientX;
        lastY = e.clientY;
        lastT = performance.now();
        dragVel = base * hoverScale + fling;
        root.style.cursor = 'grabbing';
      });
      root.addEventListener('pointermove', (e) => {
        if (!dragging || e.pointerId !== pointerId || !pathLength) return;
        const now = performance.now();
        const scale = VIEW_W / (svg.getBoundingClientRect().width || VIEW_W);
        const delta = ((e.clientX - lastX) * Math.cos(angleRad) + (e.clientY - lastY) * Math.sin(angleRad)) * scale;
        applyOffsets(progress * pathLength + delta);
        const dt = Math.max(1, now - lastT) / 1000;
        dragVel = dragVel * 0.6 + (delta / dt) * 0.4;
        lastX = e.clientX;
        lastY = e.clientY;
        lastT = now;
      });
      const endDrag = (e) => {
        if (!dragging || e.pointerId !== pointerId) return;
        dragging = false;
        pointerId = null;
        root.style.cursor = '';
        if (!reduced) {
          const release = performance.now() - lastT > 90 ? 0 : clamp(dragVel, -MAX_FLING, MAX_FLING);
          fling = release - base * hoverScale;
        }
        start();
      };
      root.addEventListener('pointerup', endDrag);
      root.addEventListener('pointercancel', endDrag);

      if (typeof IntersectionObserver !== 'undefined') {
        const io = new IntersectionObserver(([entry]) => {
          visible = entry.isIntersecting;
          if (visible) start();
          else stop();
        });
        io.observe(root);
      } else {
        start();
      }
    })();
    document.getElementById('togglePwdBtn')?.addEventListener('click', togglePassword);
    document.getElementById('modeToggleBtn')?.addEventListener('click', () => toggleAuthMode());
    mascotStage?.addEventListener('click', waveMascot);
