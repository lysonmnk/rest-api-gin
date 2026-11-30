const API_BASE = window.location.protocol.startsWith('http') ? '' : 'http://localhost:8080';
    const CARD_TONES = ['tone-pink', 'tone-teal', 'tone-orange', 'tone-yellow'];
    const HERO_INK_ARTWORKS = [
      '<svg width="148" height="126" viewBox="0 0 148 126" fill="none" aria-hidden="true"><path d="M36 124c4-32 22-48 48-48 26 0 42 16 46 48" fill="#FAFAFA" stroke="#111113" stroke-width="3" stroke-linecap="round"/><circle cx="78" cy="48" r="24" fill="#FAFAFA" stroke="#111113" stroke-width="3"/><circle cx="71" cy="46" r="8" stroke="#111113" stroke-width="2.6"/><circle cx="89" cy="46" r="8" stroke="#111113" stroke-width="2.6"/><path d="M79 46h2" stroke="#111113" stroke-width="2.4"/><circle cx="71" cy="46" r="2.2" fill="#111113"/><circle cx="89" cy="46" r="2.2" fill="#111113"/><path d="M62 29c8-8 24-10 34-2" stroke="#111113" stroke-width="2.6" stroke-linecap="round"/><rect x="10" y="68" width="54" height="44" rx="7" fill="#FAFAFA" stroke="#111113" stroke-width="3"/><path d="M37 68v44M19 82h11M19 92h9M44 82h11" stroke="#111113" stroke-width="2.6" stroke-linecap="round"/><path d="M48 68v16l4-3 4 3V68" fill="#111113"/></svg>',
      '<svg width="148" height="126" viewBox="0 0 148 126" fill="none" aria-hidden="true"><path d="M44 124c4-30 22-46 46-46s42 16 46 46" fill="#FAFAFA" stroke="#111113" stroke-width="3" stroke-linecap="round"/><path d="M62 42c0-16 12-28 28-28s28 12 28 28v18c0 13-12 24-28 24S62 73 62 60V42Z" fill="#FAFAFA" stroke="#111113" stroke-width="3"/><circle cx="81" cy="44" r="3" fill="#111113"/><circle cx="99" cy="44" r="3" fill="#111113"/><path d="M85 57c3 2.5 7 2.5 10 0" stroke="#111113" stroke-width="2.5" stroke-linecap="round"/><rect x="14" y="54" width="22" height="58" rx="4" fill="#FAFAFA" stroke="#111113" stroke-width="3"/><rect x="20" y="66" width="10" height="4" rx="2" fill="#111113"/><path d="M25 54V36m0 0-8-8m8 8 8-8" stroke="#111113" stroke-width="2.8" stroke-linecap="round"/></svg>'
    ];
    const INK_ARTWORKS = [
      '<svg width="96" height="72" viewBox="0 0 96 72" fill="none" aria-hidden="true"><rect x="8" y="12" width="50" height="44" rx="7" fill="#FAFAFA" stroke="#111113" stroke-width="2.6"/><path d="M33 12v44" stroke="#111113" stroke-width="2.6"/><path d="M16 23h10M16 32h9M40 23h10" stroke="#111113" stroke-width="2.4" stroke-linecap="round"/><path d="M44 12v14l4-2.8L52 26V12" fill="#111113"/><circle cx="71" cy="40" r="12" fill="#FAFAFA" stroke="#111113" stroke-width="2.6"/><circle cx="71" cy="40" r="5" fill="#111113"/><path d="M80 49l9 10" stroke="#111113" stroke-width="3" stroke-linecap="round"/></svg>',
      '<svg width="96" height="72" viewBox="0 0 96 72" fill="none" aria-hidden="true"><path d="M40 54c0-15 11-24 25-24s25 9 25 24" fill="#FAFAFA" stroke="#111113" stroke-width="2.6" stroke-linecap="round"/><circle cx="65" cy="24" r="14" fill="#FAFAFA" stroke="#111113" stroke-width="2.6"/><circle cx="60" cy="23" r="2.2" fill="#111113"/><circle cx="70" cy="23" r="2.2" fill="#111113"/><path d="M56 20c5-4 13-4 18 0" stroke="#111113" stroke-width="2.2" stroke-linecap="round"/><rect x="10" y="28" width="26" height="32" rx="5" fill="#FAFAFA" stroke="#111113" stroke-width="2.6"/><path d="M17 38h12M17 46h9" stroke="#111113" stroke-width="2.4" stroke-linecap="round"/></svg>',
      '<svg width="96" height="72" viewBox="0 0 96 72" fill="none" aria-hidden="true"><path d="M12 56h72" stroke="#111113" stroke-width="2.8" stroke-linecap="round"/><rect x="16" y="20" width="15" height="36" rx="3.5" fill="#FAFAFA" stroke="#111113" stroke-width="2.6"/><rect x="34" y="11" width="15" height="45" rx="3.5" fill="#111113"/><path d="M38 20h7M38 46h7" stroke="#FAFAFA" stroke-width="2.2" stroke-linecap="round"/><path d="M52 17l13-4 10 39-13 4-10-39Z" fill="#FAFAFA" stroke="#111113" stroke-width="2.6"/><path d="M58 26l6-2" stroke="#111113" stroke-width="2.2" stroke-linecap="round"/></svg>',
      '<svg width="96" height="72" viewBox="0 0 96 72" fill="none" aria-hidden="true"><path d="M12 20c11-5 24-5 36 3 12-8 25-8 36-3v35c-11-5-24-5-36 3-12-8-25-8-36-3V20Z" fill="#FAFAFA" stroke="#111113" stroke-width="2.6"/><path d="M48 23v35M22 30h15M22 39h12M59 30h15M59 39h11" stroke="#111113" stroke-width="2.4" stroke-linecap="round"/><circle cx="75" cy="14" r="6" fill="#111113"/><path d="M75 14v12" stroke="#111113" stroke-width="2.4"/></svg>'
    ];

    let allBooks = [];
    let catalogStats = null;
    let currentUser = null;
    let activeView = 'foryou';
    let activeCategory = 'Semua';
    let activeSort = '';
    let selectedBookId = null;

    function askConfirm(title, message, confirmLabel = 'Lanjutkan', danger = true) {
      return new Promise((resolve) => {
        const dialog = document.getElementById('confirmDialog');
        const okBtn = document.getElementById('confirmOkBtn');
        document.getElementById('confirmTitle').textContent = title;
        document.getElementById('confirmMessage').textContent = message;
        okBtn.textContent = confirmLabel;
        okBtn.className = 'btn-pill ' + (danger ? 'btn-danger' : 'btn-primary');
        dialog.returnValue = '';
        const onClose = () => {
          const accepted = dialog.returnValue === 'confirm';
          dialog.returnValue = '';
          resolve(accepted);
        };
        dialog.addEventListener('close', onClose, { once: true });
        dialog.showModal();
      });
    }

    function getAuthHeaders() {
      return { 'Content-Type': 'application/json' };
    }

    function getMultipartAuthHeaders() {
      return {};
    }

    let csrfToken = '';
    let csrfFetchPromise = null;

    async function ensureCsrfToken(forceRefresh = false) {
      if (!forceRefresh && csrfToken) return csrfToken;
      if (forceRefresh || !csrfFetchPromise) {
        csrfFetchPromise = fetch(API_BASE + '/api/csrf', {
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

    async function apiFetch(url, options = {}) {
      const method = String(options.method || 'GET').toUpperCase();
      const isMutating = method === 'POST' || method === 'PUT' || method === 'PATCH' || method === 'DELETE';
      const isFormData = typeof FormData !== 'undefined' && options.body instanceof FormData;

      const buildHeaders = async (forceRefresh) => {
        const base = isFormData ? getMultipartAuthHeaders() : getAuthHeaders();
        const headers = Object.assign({}, base, options.headers || {});
        if (isFormData) {
          delete headers['Content-Type'];
          delete headers['content-type'];
        }
        if (isMutating) {
          headers['X-CSRF-Token'] = await ensureCsrfToken(forceRefresh);
        }
        return headers;
      };

      const headers = await buildHeaders(false);
      let res = await fetch(url, Object.assign({}, options, {
        method,
        headers,
        credentials: 'same-origin'
      }));

      if (isMutating && res.status === 403) {
        const errPayload = await res.clone().json().catch(() => ({}));
        if (String(errPayload.message || '').toLowerCase().includes('csrf')) {
          const retryHeaders = await buildHeaders(true);
          res = await fetch(url, Object.assign({}, options, {
            method,
            headers: retryHeaders,
            credentials: 'same-origin'
          }));
        }
      }
      return res;
    }

    const MAX_PDF_BYTES = 15 * 1024 * 1024;
    let pendingRemovePdf = false;
    let currentPdfObjectUrl = '';
    let allLoans = [];
    let activeLoanFilter = 'all';

    function isAdminUser() {
      const r = String((currentUser && currentUser.role) || '').trim().toLowerCase();
      return r === 'admin' || r === 'administrator';
    }

    function applyRoleVisibility() {
      const admin = isAdminUser();
      document.querySelectorAll('.topbar-add-btn, .mobile-nav-add').forEach(el => {
        el.style.display = admin ? '' : 'none';
      });
      const replaceBtn = document.getElementById('pdfReplaceBtn');
      const deleteBtn = document.getElementById('pdfDeleteBtn');
      if (replaceBtn) replaceBtn.style.display = admin ? '' : 'none';
      if (deleteBtn) deleteBtn.style.display = admin ? '' : 'none';
    }

    function hasActiveLoanForBook(bookId) {
      return allLoans.some(l =>
        l.book_id === bookId &&
        l.status === 'borrowed' &&
        (!currentUser || l.username === currentUser.username)
      );
    }

    function syncProfileCacheFromServer(user) {
      if (!user || !user.username) return;
      const hasServerCard = Boolean(user.card_handle || user.card_role || user.card_org || user.card_motto);
      if (!hasServerCard) return;
      const cached = readSavedCardProfile(user);
      const merged = {
        displayName: user.full_name || cached.displayName || user.username,
        handle: user.card_handle || cached.handle || user.username,
        roleTitle: user.card_role || cached.roleTitle || user.role || 'Member',
        affiliation: user.card_org || cached.affiliation || 'Gin Books Katalog',
        motto: user.card_motto || cached.motto || 'Kurasi rapi, pengetahuan abadi.',
        avatarData: user.avatar_data || cached.avatarData || ''
      };
      try { localStorage.setItem(cardProfileStorageKey(user), JSON.stringify(merged)); } catch {}
    }

    window.persistLanyardAvatar = async function persistLanyardAvatar(avatarData) {
      if (!currentUser) return;
      const saved = readSavedCardProfile(currentUser);
      try {
        const res = await apiFetch(API_BASE + '/api/me/profile', {
          method: 'PUT',
          body: JSON.stringify({
            full_name: saved.displayName || currentUser.full_name || '',
            card_handle: saved.handle || currentUser.card_handle || '',
            card_role: saved.roleTitle || currentUser.card_role || '',
            card_org: saved.affiliation || currentUser.card_org || '',
            card_motto: saved.motto || currentUser.card_motto || '',
            avatar_data: avatarData || ''
          })
        });
        if (res.ok) {
          const payload = await res.json().catch(() => ({}));
          if (payload.data) currentUser = payload.data;
        }
      } catch {}
    };

    function formatPdfSize(bytes) {
      const n = Number(bytes) || 0;
      if (n <= 0) return '0 B';
      if (n < 1024) return n + ' B';
      if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
      return (n / (1024 * 1024)).toFixed(2) + ' MB';
    }

    function showToast(msg, type = 'success') {
      const toast = document.getElementById('toast');
      toast.className = 'toast ' + type;
      toast.textContent = msg;
      toast.style.display = 'block';
      setTimeout(() => { toast.style.display = 'none'; }, 3000);
    }

    function toggleSidebar(force) {
      const sb = document.getElementById('sidebar');
      const bd = document.getElementById('sidebarBackdrop');
      const open = typeof force === 'boolean' ? force : !sb.classList.contains('open');
      sb.classList.toggle('open', open);
      if (bd) bd.classList.toggle('open', open);
    }

    async function checkAuth() {
      try {
        const res = await apiFetch(API_BASE + '/api/me');
        if (!res.ok) {
          window.location.href = '/login';
          return false;
        }
        const payload = await res.json();
        const user = payload.data || payload;
        if (user && user.username) {
          currentUser = user;
          syncProfileCacheFromServer(user);
          syncSidebarIdentity();
          applyRoleVisibility();
        }
        await ensureCsrfToken(true).catch(() => {});
        return true;
      } catch (err) {
        window.location.href = '/login';
        return false;
      }
    }

    async function logout() {
      const confirmed = await askConfirm('Keluar dari Gin Books?', 'Sesi Anda akan diakhiri dan Anda harus masuk kembali.', 'Ya, Keluar', true);
      if (!confirmed) return;
      try {
        await apiFetch(API_BASE + '/api/logout', { method: 'POST' });
      } catch (e) {}
      csrfToken = '';
      localStorage.removeItem('user_profile');
      window.location.href = '/login';
    }

    async function loadBooks(searchQuery = '') {
      try {
        const params = new URLSearchParams();
        if (searchQuery) params.set('q', searchQuery);
        if (activeSort) params.set('sort', activeSort);
        const url = API_BASE + '/api/books' + (params.toString() ? '?' + params.toString() : '');
        const res = await apiFetch(url);
        if (res.status === 401) {
          window.location.href = '/login';
          return;
        }
        const payload = await res.json();
        allBooks = Array.isArray(payload.data) ? payload.data : [];
        if (allBooks.length > 0 && !allBooks.some(b => b.id === selectedBookId)) {
          selectedBookId = allBooks[0].id;
        } else if (allBooks.length === 0) {
          selectedBookId = null;
        }
        updateSidebarCounts();
        loadStats();
        renderCurrentView();
        renderDock();
      } catch (err) {
        showToast('Gagal memuat data buku', 'error');
      }
    }

    async function loadStats() {
      try {
        const res = await apiFetch(API_BASE + '/api/books/stats');
        if (res.ok) {
          const payload = await res.json();
          if (payload && payload.data) {
            catalogStats = payload.data;
            renderTelemetry();
            return;
          }
        }
      } catch (e) {}
      renderTelemetry();
    }

    function computeLocalStats() {
      const catCounts = {};
      let totalStock = 0;
      let bookmarked = 0;
      let lowStock = 0;
      allBooks.forEach(b => {
        totalStock += Number(b.stock) || 0;
        if (b.is_bookmarked) bookmarked++;
        if ((Number(b.stock) || 0) <= 5) lowStock++;
        const cat = (b.category || 'Umum').trim() || 'Umum';
        catCounts[cat] = (catCounts[cat] || 0) + 1;
      });
      const categories = Object.keys(catCounts)
        .map(name => ({ name, count: catCounts[name] }))
        .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
      return { total_books: allBooks.length, total_stock: totalStock, bookmarked_count: bookmarked, low_stock_count: lowStock, categories };
    }

    function renderTelemetry() {
      const stats = catalogStats || computeLocalStats();
      const stockEl = document.getElementById('statTotalStock');
      const bmEl = document.getElementById('statBookmarks');
      const lowEl = document.getElementById('statLowStock');
      if (stockEl) stockEl.textContent = String(stats.total_stock || 0);
      if (bmEl) bmEl.textContent = String(stats.bookmarked_count || 0);
      if (lowEl) lowEl.textContent = String(stats.low_stock_count || 0);

      const barList = document.getElementById('categoryBarList');
      if (!barList) return;
      barList.innerHTML = '';
      const cats = Array.isArray(stats.categories) ? stats.categories.slice(0, 4) : [];
      const maxCount = Math.max(1, ...cats.map(c => c.count || 0));
      cats.forEach(c => {
        const row = document.createElement('div');
        row.className = 'cat-bar-row';
        const meta = document.createElement('div');
        meta.className = 'cat-bar-meta';
        const name = document.createElement('span');
        name.textContent = c.name;
        const count = document.createElement('span');
        count.className = 'mono-tag';
        count.textContent = String(c.count) + ' buku';
        meta.appendChild(name);
        meta.appendChild(count);
        const track = document.createElement('div');
        track.className = 'cat-bar-track';
        const fill = document.createElement('div');
        fill.className = 'cat-bar-fill';
        fill.style.width = Math.round(((c.count || 0) / maxCount) * 100) + '%';
        track.appendChild(fill);
        row.appendChild(meta);
        row.appendChild(track);
        barList.appendChild(row);
      });
      renderPinnedFocus();
    }

    function renderPinnedFocus() {
      const box = document.getElementById('pinnedFocusCard');
      if (!box) return;
      box.innerHTML = '';
      const book = allBooks.find(b => b.id === selectedBookId) || allBooks[0];
      if (!book) {
        const p = document.createElement('p');
        p.className = 'focus-desc';
        p.textContent = 'Pilih buku di katalog untuk melihat ringkasan dan detail ISBN.';
        box.appendChild(p);
        return;
      }

      const head = document.createElement('div');
      head.style.display = 'flex';
      head.style.justifyContent = 'space-between';
      head.style.alignItems = 'center';
      head.style.gap = '8px';

      const cat = document.createElement('span');
      cat.className = 'nav-count';
      cat.textContent = book.category || 'Umum';

      const meta = document.createElement('span');
      meta.className = 'mono-tag';
      meta.style.color = 'var(--text-muted)';
      meta.textContent = (book.publish_year > 0 ? book.publish_year + ' • ' : '') + (book.isbn || 'Tanpa ISBN');

      head.appendChild(cat);
      head.appendChild(meta);

      const title = document.createElement('div');
      title.className = 'row-title';
      title.textContent = book.title;

      const desc = document.createElement('p');
      desc.className = 'focus-desc';
      desc.textContent = book.description || 'Belum ada ringkasan untuk buku ini. Klik Edit untuk melengkapi deskripsi.';

      box.appendChild(head);
      box.appendChild(title);
      box.appendChild(desc);
    }

    async function downloadBooksCSV() {
      try {
        const params = new URLSearchParams();
        const q = document.getElementById('searchInput').value.trim();
        if (q) params.set('q', q);
        if (activeSort) params.set('sort', activeSort);
        const res = await apiFetch(API_BASE + '/api/books/export' + (params.toString() ? '?' + params.toString() : ''));
        if (!res.ok) {
          showToast('Gagal mengekspor CSV', 'error');
          return;
        }
        const blob = await res.blob();
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = 'gin-books-katalog.csv';
        document.body.appendChild(a);
        a.click();
        a.remove();
        URL.revokeObjectURL(url);
        showToast('Berkas gin-books-katalog.csv diunduh');
      } catch (err) {
        showToast('Gagal mengekspor CSV', 'error');
      }
    }

    function updateSidebarCounts() {
      const lowCount = allBooks.filter(b => (b.stock || 0) <= 5).length;
      const activeLoans = allLoans.filter(l => l.status === 'borrowed').length;
      document.getElementById('navTotalCount').textContent = String(allBooks.length);
      document.getElementById('navSavedCount').textContent = String(allBooks.filter(b => b.is_bookmarked).length);
      const lowEl = document.getElementById('navLowCount');
      lowEl.textContent = String(lowCount);
      lowEl.classList.toggle('nav-count--warn', lowCount > 0);
      const loansEl = document.getElementById('navLoansCount');
      if (loansEl) loansEl.textContent = String(activeLoans);
    }

    function formatShortDate(iso) {
      if (!iso) return '-';
      const d = new Date(iso);
      if (Number.isNaN(d.getTime())) return '-';
      return d.toLocaleDateString('id-ID', { day: '2-digit', month: 'short', year: 'numeric' });
    }

    async function loadLoans() {
      try {
        const res = await apiFetch(API_BASE + '/api/loans');
        if (!res.ok) return;
        const payload = await res.json().catch(() => ({}));
        allLoans = Array.isArray(payload.data) ? payload.data : [];
        updateSidebarCounts();
        renderCurrentView();
        renderDock();
      } catch {}
    }

    async function borrowBook(bookId) {
      try {
        const res = await apiFetch(API_BASE + '/api/loans', {
          method: 'POST',
          body: JSON.stringify({ book_id: bookId, days: 7 })
        });
        const payload = await res.json().catch(() => ({}));
        if (!res.ok) {
          showToast(payload.message || 'Gagal meminjam buku', 'error');
          return;
        }
        showToast('Berhasil meminjam buku untuk 7 hari!');
        await Promise.all([loadLoans(), loadBooks(document.getElementById('searchInput').value.trim())]);
      } catch {
        showToast('Koneksi gagal saat meminjam buku', 'error');
      }
    }

    async function returnLoan(loanId) {
      try {
        const res = await apiFetch(API_BASE + '/api/loans/' + loanId + '/return', {
          method: 'PATCH'
        });
        const payload = await res.json().catch(() => ({}));
        if (!res.ok) {
          showToast(payload.message || 'Gagal mengembalikan buku', 'error');
          return;
        }
        showToast('Buku berhasil dikembalikan & stok diperbarui!');
        await Promise.all([loadLoans(), loadBooks(document.getElementById('searchInput').value.trim())]);
      } catch {
        showToast('Koneksi gagal saat mengembalikan buku', 'error');
      }
    }

    function renderLoanFilterBar() {
      const bar = document.getElementById('loanFilterBar');
      if (!bar) return;
      bar.innerHTML = '';
      const defs = [
        ['all', 'Semua'],
        ['borrowed', 'Dipinjam'],
        ['overdue', 'Terlambat'],
        ['returned', 'Dikembalikan']
      ];
      defs.forEach(([key, label]) => {
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'filter-pill' + (activeLoanFilter === key ? ' active' : '');
        btn.textContent = label;
        btn.addEventListener('click', () => {
          activeLoanFilter = key;
          renderLoansTable();
        });
        bar.appendChild(btn);
      });
    }

    function renderLoansTable() {
      renderLoanFilterBar();
      const tbody = document.getElementById('loansTableBody');
      if (!tbody) return;
      tbody.innerHTML = '';
      const now = Date.now();
      const filtered = allLoans.filter((loan) => {
        const isOverdue = Boolean(loan.is_overdue) || (loan.status === 'borrowed' && loan.due_at && Date.parse(loan.due_at) < now);
        if (activeLoanFilter === 'borrowed') return loan.status === 'borrowed';
        if (activeLoanFilter === 'returned') return loan.status === 'returned';
        if (activeLoanFilter === 'overdue') return isOverdue;
        return true;
      });
      filtered.forEach((loan) => {
        const tr = document.createElement('tr');
        tr.appendChild(makeCell('#' + loan.id, 'mono-tag'));

        const bookTd = document.createElement('td');
        const t = document.createElement('div');
        t.style.fontWeight = '600';
        t.textContent = loan.book_title || ('Buku #' + loan.book_id);
        const a = document.createElement('div');
        a.style.fontSize = '12.5px';
        a.style.color = 'var(--text-muted)';
        a.textContent = loan.book_author || '';
        bookTd.appendChild(t);
        if (loan.book_author) bookTd.appendChild(a);
        tr.appendChild(bookTd);

        tr.appendChild(makeCell((loan.borrower || loan.username || '-') + ' (@' + (loan.username || '-') + ')'));
        tr.appendChild(makeCell(formatShortDate(loan.borrowed_at), 'mono-tag'));
        tr.appendChild(makeCell(formatShortDate(loan.due_at), 'mono-tag'));

        const stTd = document.createElement('td');
        const pill = document.createElement('span');
        const returned = loan.status === 'returned';
        const isOverdue = Boolean(loan.is_overdue) || (!returned && loan.due_at && Date.parse(loan.due_at) < now);
        pill.className = 'loan-pill' + (returned ? ' loan-pill--returned' : (isOverdue ? ' loan-pill--overdue' : ''));
        pill.textContent = returned ? 'Dikembalikan' : (isOverdue ? 'Terlambat' : 'Dipinjam');
        stTd.appendChild(pill);
        tr.appendChild(stTd);

        const actTd = document.createElement('td');
        const actWrap = document.createElement('div');
        actWrap.className = 'table-actions';
        if (!returned) {
          const retBtn = document.createElement('button');
          retBtn.type = 'button';
          retBtn.className = 'btn-xs btn-xs--accent';
          retBtn.textContent = 'Kembalikan';
          retBtn.addEventListener('click', () => returnLoan(loan.id));
          actWrap.appendChild(retBtn);
        } else {
          const doneTxt = document.createElement('span');
          doneTxt.style.fontSize = '12.5px';
          doneTxt.style.color = 'var(--text-muted)';
          doneTxt.textContent = formatShortDate(loan.returned_at);
          actWrap.appendChild(doneTxt);
        }
        actTd.appendChild(actWrap);
        tr.appendChild(actTd);
        tbody.appendChild(tr);
      });
    }

    let enterProfilePending = false;
    let isEditingProfile = false;

    function switchView(view) {
      const prevView = activeView;
      activeView = view;
      enterProfilePending = (view === 'settings' && prevView !== 'settings');
      if (view !== 'settings') isEditingProfile = false;
      document.querySelectorAll('.nav-btn, .mobile-nav-btn[data-view]').forEach(btn => {
        btn.classList.toggle('active', btn.dataset.view === view);
      });
      document.getElementById('sidebarUserChip')?.classList.toggle('active', view === 'settings');
      document.getElementById('mobileProfileBtn')?.classList.toggle('active', view === 'settings');
      toggleSidebar(false);
      if (view === 'search') {
        document.getElementById('searchInput').focus();
      }
      renderCurrentView();
      window.scrollTo({ top: 0, behavior: 'smooth' });
    }

    function getFilteredBooks() {
      let list = [...allBooks];
      if (activeView === 'bookmarks') list = list.filter(b => b.is_bookmarked);
      if (activeView === 'lowstock') list = list.filter(b => (b.stock || 0) <= 5);
      if (activeCategory !== 'Semua' && (activeView === 'foryou' || activeView === 'search' || activeView === 'bookmarks')) {
        list = list.filter(b => (b.category || 'Umum').toLowerCase() === activeCategory.toLowerCase());
      }
      return list;
    }

    function renderCurrentView() {
      const titles = {
        foryou: 'Untuk Kamu',
        search: 'Cari Buku',
        library: 'Semua Koleksi',
        bookmarks: 'Buku Tersimpan',
        lowstock: 'Stok Menipis',
        loans: 'Sirkulasi Pinjaman',
        settings: 'Profil & Ringkasan'
      };
      document.getElementById('viewTitle').textContent = titles[activeView] || 'Koleksi';
      const searchWrap = document.querySelector('.search-wrap');
      if (searchWrap) searchWrap.style.display = (activeView === 'settings' || activeView === 'loans') ? 'none' : '';

      const editorialEl = document.getElementById('editorialSection');
      const tableEl = document.getElementById('tableSection');
      const loansEl = document.getElementById('loansSection');
      const profileEl = document.getElementById('profileSection');
      const emptyEl = document.getElementById('emptyMessage');
      const metaBar = document.getElementById('viewMetaBar');
      const metaText = document.getElementById('viewMetaText');
      const metaAction = document.getElementById('viewMetaAction');

      editorialEl.style.display = 'none';
      tableEl.style.display = 'none';
      if (loansEl) loansEl.style.display = 'none';
      profileEl.style.display = 'none';
      emptyEl.style.display = 'none';
      if (metaBar) metaBar.style.display = 'none';
      if (metaAction) metaAction.style.display = 'none';

      if (activeView === 'loans') {
        const activeCount = allLoans.filter(l => l.status === 'borrowed').length;
        if (metaBar && metaText) {
          metaBar.style.display = 'flex';
          metaText.textContent = activeCount > 0
            ? `${activeCount} pinjaman aktif • ${allLoans.length} total riwayat sirkulasi`
            : `${allLoans.length} riwayat sirkulasi peminjaman`;
          if (metaAction) {
            metaAction.style.display = 'inline-flex';
            metaAction.textContent = 'Jelajahi Koleksi';
            metaAction.onclick = () => switchView('library');
          }
        }
        if (allLoans.length === 0) {
          emptyEl.textContent = 'Belum ada riwayat peminjaman. Pilih buku di Beranda atau Koleksi lalu klik Pinjam.';
          emptyEl.style.display = 'block';
          renderDock();
          return;
        }
        if (loansEl) loansEl.style.display = 'block';
        renderLoansTable();
        renderDock();
        return;
      }

      if (activeView === 'settings') {
        profileEl.style.display = 'block';
        const shouldEnter = enterProfilePending;
        enterProfilePending = false;
        renderProfile(shouldEnter);
        renderDock();
        return;
      }

      renderDock();

      if (activeView === 'foryou' || activeView === 'search' || activeView === 'bookmarks') {
        renderCategoryPills();
      }
      const list = getFilteredBooks();
      const emptyCopy = {
        bookmarks: 'Belum ada buku yang disimpan. Klik ikon bookmark di buku mana saja untuk menyimpannya.',
        lowstock: 'Semua stok buku saat ini masih aman di atas 5 pcs.',
        library: 'Belum ada buku di dalam koleksi. Tambahkan buku pertama Anda.',
        search: 'Tidak ada buku yang cocok dengan kata kunci atau kategori ini.'
      };

      if (activeView === 'library' || activeView === 'lowstock') {
        if (metaBar && metaText && list.length > 0) {
          metaBar.style.display = 'flex';
          metaText.textContent = activeView === 'lowstock'
            ? `${list.length} judul perlu restok (stok ≤ 5 pcs)`
            : `${list.length} judul terdaftar di katalog`;
          if (metaAction) {
            metaAction.style.display = 'inline-flex';
            metaAction.textContent = 'Ekspor CSV';
            metaAction.onclick = () => downloadBooksCSV();
          }
        }
        if (list.length === 0) {
          emptyEl.textContent = emptyCopy[activeView] || 'Belum ada data buku.';
          emptyEl.style.display = 'block';
          return;
        }
        tableEl.style.display = 'block';
        renderTable(list);
        return;
      }

      editorialEl.style.display = 'block';
      const showHero = activeView === 'foryou';
      document.getElementById('pinnedEditorialSection')?.classList.toggle('is-focused-grid', !showHero);
      document.getElementById('heroGrid').style.display = showHero ? 'grid' : 'none';
      document.getElementById('highlightsHeader').style.display = showHero ? 'flex' : 'none';
      document.getElementById('highlightList').style.display = showHero ? 'flex' : 'none';

      if (!showHero && metaBar && metaText) {
        metaBar.style.display = 'flex';
        metaText.textContent = activeView === 'bookmarks'
          ? `${list.length} buku dalam daftar tersimpan Anda`
          : `Menampilkan ${list.length} hasil katalog`;
        if (activeView === 'bookmarks' && list.length === 0 && metaAction) {
          metaAction.style.display = 'inline-flex';
          metaAction.textContent = 'Jelajahi Katalog';
          metaAction.onclick = () => switchView('foryou');
        }
      }

      if (showHero) {
        renderHero(allBooks.slice(0, 2));
        renderHighlights(allBooks.slice(0, 5));
      }
      renderTelemetry();
      renderCardsGrid(list);
      if (list.length === 0) {
        emptyEl.textContent = emptyCopy[activeView] || 'Belum ada buku yang cocok dengan filter saat ini.';
        emptyEl.style.display = 'block';
      }
    }

    function createStaticSvg(svgMarkup) {
      const wrap = document.createElement('span');
      wrap.innerHTML = svgMarkup;
      return wrap.firstElementChild;
    }

    function renderHero(featured) {
      const grid = document.getElementById('heroGrid');
      grid.innerHTML = '';
      if (featured.length === 0) return;

      featured.forEach((book, idx) => {
        const card = document.createElement('article');
        card.className = 'hero-card ' + (idx === 0 ? 'hero-card--yellow' : 'hero-card--orange');
        card.tabIndex = 0;
        card.setAttribute('aria-label', 'Pilih buku unggulan ' + book.title);
        card.addEventListener('click', () => selectBook(book.id));
        card.addEventListener('keydown', (e) => {
          if ((e.key === 'Enter' || e.key === ' ') && !e.target.closest('button')) {
            e.preventDefault();
            selectBook(book.id);
          }
        });

        const emblem = createStaticSvg('<svg viewBox="0 0 256 256" fill="none" aria-hidden="true"><path fill="#111113" d="M 122 34 A 100 100 0 0 1 208.6 84 L 165.3 109 A 50 50 0 1 0 170.3 147 H 122 V 114 H 220 A 100 100 0 0 1 222 134 A 100 100 0 1 1 122 34 Z"/><path fill="#111113" d="M 186 24 H 226 A 8 8 0 0 1 234 32 V 72 L 186 24 Z"/></svg>');
        emblem.setAttribute('class', 'hero-emblem-bg');

        const left = document.createElement('div');
        left.className = 'hero-content';
        const pill = document.createElement('span');
        pill.className = 'hero-meta-pill';
        pill.textContent = book.author + ' • ' + (book.publish_year > 0 ? book.publish_year : 'Baru');

        const title = document.createElement('h3');
        title.textContent = book.title;

        const actions = document.createElement('div');
        actions.className = 'hero-actions';

        const editBtn = document.createElement('button');
        editBtn.type = 'button';
        editBtn.className = 'btn-pill btn-dark';
        editBtn.textContent = idx === 0 ? 'Kelola Buku' : 'Stok: ' + (book.stock || 0) + ' pcs';
        editBtn.addEventListener('click', (e) => {
          e.stopPropagation();
          openEditModal(book);
        });
        actions.appendChild(editBtn);

        left.appendChild(pill);
        left.appendChild(title);
        left.appendChild(actions);

        const art = document.createElement('div');
        art.className = 'hero-art';
        art.appendChild(createStaticSvg(HERO_INK_ARTWORKS[idx % HERO_INK_ARTWORKS.length]));

        card.appendChild(emblem);
        card.appendChild(left);
        card.appendChild(art);
        grid.appendChild(card);
      });
    }

    function renderHighlights(items) {
      const list = document.getElementById('highlightList');
      list.innerHTML = '';
      const tileColors = ['var(--pink)', 'var(--teal)', 'var(--yellow)'];

      items.forEach((book, idx) => {
        const row = document.createElement('div');
        row.className = 'highlight-row parallax-card' + (book.id === selectedBookId ? ' is-selected' : '');
        row.dataset.parallax = String(((idx % 3) - 1) * 0.03);
        row.tabIndex = 0;
        row.addEventListener('click', () => selectBook(book.id));
        row.addEventListener('keydown', (e) => {
          if ((e.key === 'Enter' || e.key === ' ') && !e.target.closest('button')) {
            e.preventDefault();
            selectBook(book.id);
          }
        });

        const thumb = document.createElement('div');
        thumb.className = 'thumb-tile';
        thumb.style.background = tileColors[idx % tileColors.length];
        const mini = createStaticSvg(INK_ARTWORKS[idx % INK_ARTWORKS.length]);
        mini.setAttribute('width', '28');
        mini.setAttribute('height', '24');
        thumb.appendChild(mini);

        const info = document.createElement('div');
        info.style.minWidth = '0';
        const t = document.createElement('div');
        t.className = 'row-title';
        t.textContent = book.title;
        const s = document.createElement('div');
        s.className = 'row-sub';
        s.textContent = book.author;
        info.appendChild(t);
        info.appendChild(s);

        const cat = document.createElement('div');
        cat.className = 'row-cat';
        cat.textContent = book.category || 'Umum';

        const stock = document.createElement('div');
        stock.className = 'row-stock';
        stock.textContent = (book.stock || 0) + ' pcs';

        const bmBtn = document.createElement('button');
        bmBtn.type = 'button';
        bmBtn.className = 'icon-btn' + (book.is_bookmarked ? ' is-active' : '');
        bmBtn.setAttribute('aria-label', 'Simpan buku ' + book.title);
        const bmIcon = createStaticSvg('<svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/></svg>');
        if (book.is_bookmarked) bmIcon.setAttribute('fill', 'currentColor');
        bmBtn.appendChild(bmIcon);
        bmBtn.addEventListener('click', (e) => {
          e.stopPropagation();
          toggleBookmark(book.id);
        });

        row.appendChild(thumb);
        row.appendChild(info);
        row.appendChild(cat);
        row.appendChild(stock);
        row.appendChild(bmBtn);
        list.appendChild(row);
      });
    }

    function renderCategoryPills() {
      const container = document.getElementById('categoryPills');
      container.innerHTML = '';
      const source = activeView === 'bookmarks' ? allBooks.filter(b => b.is_bookmarked) : allBooks;
      const cats = ['Semua'];
      source.forEach(b => {
        const c = (b.category || 'Umum').trim();
        if (c && !cats.includes(c)) cats.push(c);
      });
      if (!cats.includes(activeCategory)) activeCategory = 'Semua';

      cats.forEach(cat => {
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'filter-pill' + (activeCategory === cat ? ' active' : '');
        btn.textContent = cat;
        btn.addEventListener('click', () => {
          activeCategory = cat;
          renderCurrentView();
        });
        container.appendChild(btn);
      });
    }

    function renderCardsGrid(books) {
      const grid = document.getElementById('cardsGrid');
      grid.innerHTML = '';

      books.forEach((book, idx) => {
        const card = document.createElement('article');
        card.className = 'book-card' + (book.id === selectedBookId ? ' is-selected' : '');
        card.dataset.col = String(idx % 2);
        card.tabIndex = 0;
        card.setAttribute('aria-label', 'Pilih buku ' + book.title);
        card.addEventListener('click', () => selectBook(book.id));
        card.addEventListener('keydown', (e) => {
          if ((e.key === 'Enter' || e.key === ' ') && !e.target.closest('button')) {
            e.preventDefault();
            selectBook(book.id);
          }
        });

        const surface = document.createElement('div');
        surface.className = 'book-card-surface ' + CARD_TONES[idx % CARD_TONES.length];

        const sheen = document.createElement('div');
        sheen.className = 'card-sheen';

        const top = document.createElement('div');
        top.className = 'book-card-top';
        const badge = document.createElement('span');
        badge.className = 'card-badge';
        badge.textContent = book.category || 'Umum';
        const art = createStaticSvg(INK_ARTWORKS[idx % INK_ARTWORKS.length]);
        art.setAttribute('class', 'book-card-art');
        top.appendChild(badge);
        top.appendChild(art);

        const mid = document.createElement('div');
        const title = document.createElement('h3');
        title.className = 'book-card-title';
        title.textContent = book.title;
        const author = document.createElement('div');
        author.className = 'book-card-author';
        author.textContent = book.author;
        mid.appendChild(title);
        mid.appendChild(author);

        const foot = document.createElement('div');
        foot.className = 'book-card-foot';
        const stockText = document.createElement('span');
        stockText.className = 'mono-tag';
        stockText.textContent = (book.stock || 0) + ' pcs';

        const rightFoot = document.createElement('div');
        rightFoot.style.display = 'flex';
        rightFoot.style.alignItems = 'center';
        rightFoot.style.gap = '10px';

        const hint = document.createElement('span');
        hint.className = 'card-inspect-hint';
        hint.textContent = 'Inspeksi →';

        const bmBtn = document.createElement('button');
        bmBtn.type = 'button';
        bmBtn.className = 'card-bm-btn' + (book.is_bookmarked ? ' is-active' : '');
        bmBtn.setAttribute('aria-label', book.is_bookmarked ? 'Hapus dari Tersimpan' : 'Simpan buku ' + book.title);
        bmBtn.setAttribute('aria-pressed', book.is_bookmarked ? 'true' : 'false');
        bmBtn.appendChild(createStaticSvg('<svg width="15" height="15" viewBox="0 0 24 24" fill="' + (book.is_bookmarked ? 'currentColor' : 'none') + '" stroke="currentColor" stroke-width="2.2" aria-hidden="true"><path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/></svg>'));
        bmBtn.addEventListener('click', (e) => {
          e.stopPropagation();
          toggleBookmark(book.id);
        });

        const editBtn = document.createElement('button');
        editBtn.type = 'button';
        editBtn.className = 'card-mini-btn';
        editBtn.textContent = 'Edit';
        editBtn.addEventListener('click', (e) => {
          e.stopPropagation();
          openEditModal(book);
        });

        rightFoot.appendChild(hint);
        if (book.pdf_name) {
          const pdfBtn = document.createElement('button');
          pdfBtn.type = 'button';
          pdfBtn.className = 'card-mini-btn';
          pdfBtn.title = 'Baca PDF: ' + book.pdf_name;
          pdfBtn.textContent = 'PDF';
          pdfBtn.addEventListener('click', (e) => {
            e.stopPropagation();
            openBookPdf(book.id);
          });
          rightFoot.appendChild(pdfBtn);
        }
        const alreadyBorrowed = hasActiveLoanForBook(book.id);
        if ((book.stock || 0) > 0 || alreadyBorrowed) {
          const borrowBtn = document.createElement('button');
          borrowBtn.type = 'button';
          borrowBtn.className = 'card-mini-btn';
          borrowBtn.textContent = alreadyBorrowed ? 'Dipinjam' : 'Pinjam';
          borrowBtn.disabled = alreadyBorrowed;
          borrowBtn.addEventListener('click', (e) => {
            e.stopPropagation();
            if (!alreadyBorrowed) borrowBook(book.id);
          });
          rightFoot.appendChild(borrowBtn);
        }
        rightFoot.appendChild(bmBtn);
        if (isAdminUser()) rightFoot.appendChild(editBtn);
        foot.appendChild(stockText);
        foot.appendChild(rightFoot);

        surface.appendChild(sheen);
        surface.appendChild(top);
        surface.appendChild(mid);
        surface.appendChild(foot);
        card.appendChild(surface);
        grid.appendChild(card);
      });
    }

    function makeCell(text, className) {
      const td = document.createElement('td');
      if (className) td.className = className;
      td.textContent = text;
      return td;
    }

    function renderTable(books) {
      const tbody = document.getElementById('booksTableBody');
      tbody.innerHTML = '';

      books.forEach(book => {
        const tr = document.createElement('tr');
        tr.addEventListener('click', () => selectBook(book.id));

        tr.appendChild(makeCell('#' + book.id, 'mono-tag'));
        tr.appendChild(makeCell(book.title));
        tr.appendChild(makeCell(book.author));
        tr.appendChild(makeCell(book.category || 'Umum'));
        tr.appendChild(makeCell(book.isbn || '-', 'mono-tag'));
        tr.appendChild(makeCell(book.publish_year > 0 ? String(book.publish_year) : '-', 'mono-tag'));

        const stockTd = document.createElement('td');
        const stockBadge = document.createElement('span');
        const qty = book.stock || 0;
        stockBadge.className = 'stock-pill' + (qty <= 5 ? ' stock-pill--low' : '');
        stockBadge.textContent = qty + ' pcs';
        stockTd.appendChild(stockBadge);
        tr.appendChild(stockTd);

        const actTd = document.createElement('td');
        const actWrap = document.createElement('div');
        actWrap.className = 'table-actions';

        const plusBtn = document.createElement('button');
        plusBtn.type = 'button';
        plusBtn.className = 'btn-xs';
        plusBtn.textContent = '+1 Stok';
        plusBtn.addEventListener('click', (e) => {
          e.stopPropagation();
          adjustStock(book.id, 1);
        });

        const editBtn = document.createElement('button');
        editBtn.type = 'button';
        editBtn.className = 'btn-xs';
        editBtn.textContent = 'Edit';
        editBtn.addEventListener('click', (e) => {
          e.stopPropagation();
          openEditModal(book);
        });

        const delBtn = document.createElement('button');
        delBtn.type = 'button';
        delBtn.className = 'btn-xs btn-xs--danger';
        delBtn.textContent = 'Hapus';
        delBtn.addEventListener('click', (e) => {
          e.stopPropagation();
          deleteBook(book.id);
        });

        const admin = isAdminUser();
        const alreadyBorrowed = hasActiveLoanForBook(book.id);
        if (admin) actWrap.appendChild(plusBtn);
        if (qty > 0 || alreadyBorrowed) {
          const borrowBtn = document.createElement('button');
          borrowBtn.type = 'button';
          borrowBtn.className = 'btn-xs' + (alreadyBorrowed ? '' : ' btn-xs--accent');
          borrowBtn.textContent = alreadyBorrowed ? 'Dipinjam' : 'Pinjam';
          borrowBtn.disabled = alreadyBorrowed;
          borrowBtn.addEventListener('click', (e) => {
            e.stopPropagation();
            if (!alreadyBorrowed) borrowBook(book.id);
          });
          actWrap.appendChild(borrowBtn);
        }
        if (book.pdf_name) {
          const pdfBtn = document.createElement('button');
          pdfBtn.type = 'button';
          pdfBtn.className = 'btn-xs btn-xs--accent';
          pdfBtn.textContent = 'PDF';
          pdfBtn.title = 'Baca PDF: ' + book.pdf_name;
          pdfBtn.addEventListener('click', (e) => {
            e.stopPropagation();
            openBookPdf(book.id);
          });
          actWrap.appendChild(pdfBtn);
        }
        if (admin) {
          actWrap.appendChild(editBtn);
          actWrap.appendChild(delBtn);
        }
        actTd.appendChild(actWrap);
        tr.appendChild(actTd);

        tbody.appendChild(tr);
      });
    }

    function cardProfileStorageKey(user) {
      return 'gin_books_card_profile_' + ((user && user.username) || 'default');
    }

    function readSavedCardProfile(user) {
      try {
        const raw = localStorage.getItem(cardProfileStorageKey(user));
        return raw ? (JSON.parse(raw) || {}) : {};
      } catch {
        return {};
      }
    }

    function syncSidebarIdentity() {
      if (!currentUser) return;
      const saved = readSavedCardProfile(currentUser);
      const displayName = (saved.displayName || '').trim() || currentUser.full_name || currentUser.username;
      const displayRole = (saved.roleTitle || '').trim() || currentUser.role || 'User';
      const initial = (displayName || 'G').trim().charAt(0).toUpperCase() || 'G';
      const nameEl = document.getElementById('userNameLabel');
      const roleEl = document.getElementById('userRoleLabel');
      const avatarEl = document.getElementById('userAvatarInitial');
      const mobAvatarEl = document.getElementById('mobileAvatarInitial');
      if (nameEl) nameEl.textContent = displayName;
      if (roleEl) roleEl.textContent = displayRole;
      if (avatarEl) avatarEl.textContent = initial;
      if (mobAvatarEl) mobAvatarEl.textContent = initial;
    }

    function renderProfile(enter = false) {
      const panel = document.getElementById('profilePanel');
      panel.innerHTML = '';

      const saved = readSavedCardProfile(currentUser);
      const effName = (saved.displayName || '').trim() || currentUser?.full_name || currentUser?.username || '-';
      const effHandle = '@' + (((saved.handle || '').trim().replace(/^@+/, '')) || currentUser?.username || 'user');
      const effRole = (saved.roleTitle || '').trim() || currentUser?.role || 'Member';
      const effOrg = (saved.affiliation || '').trim() || 'Gin Books Katalog';
      const effMotto = (saved.motto || '').trim() || 'Kurasi rapi, pengetahuan abadi.';

      const headRow = document.createElement('div');
      headRow.className = 'profile-head-row';
      const head = document.createElement('div');
      head.className = 'profile-head';
      const title = document.createElement('h2');
      title.textContent = isEditingProfile ? 'Ubah Identitas Kartu' : 'Kartu Identitas Katalog';
      const sub = document.createElement('p');
      sub.textContent = isEditingProfile
        ? 'Pratinjau perubahan langsung tampil di kartu 3D sebelah kiri.'
        : 'Ringkasan profil dan koleksi yang tersinkron ke lanyard 3D Anda.';
      head.appendChild(title);
      head.appendChild(sub);
      headRow.appendChild(head);

      if (!isEditingProfile) {
        const editToggle = document.createElement('button');
        editToggle.type = 'button';
        editToggle.id = 'profileEditToggleBtn';
        editToggle.className = 'btn-pill btn-ghost';
        editToggle.style.padding = '7px 14px';
        editToggle.style.fontSize = '13px';
        editToggle.style.minHeight = '36px';
        editToggle.textContent = 'Ubah';
        editToggle.onclick = () => {
          isEditingProfile = true;
          renderProfile(false);
          document.getElementById('profNameInput')?.focus();
        };
        headRow.appendChild(editToggle);
      }
      panel.appendChild(headRow);

      const metaStrip = document.createElement('div');
      metaStrip.className = 'profile-meta-strip';
      const statsItems = [
        ['Total Judul', String(allBooks.length) + ' judul'],
        ['Stok Tersedia', String(allBooks.reduce((acc, b) => acc + (b.stock || 0), 0)) + ' pcs'],
        ['Tersimpan', String(allBooks.filter(b => b.is_bookmarked).length) + ' judul']
      ];
      statsItems.forEach(([lbl, val]) => {
        const item = document.createElement('div');
        item.className = 'profile-meta-item';
        const s = document.createElement('span');
        s.textContent = lbl;
        const b = document.createElement('strong');
        b.textContent = val;
        item.appendChild(s);
        item.appendChild(b);
        metaStrip.appendChild(item);
      });
      panel.appendChild(metaStrip);

      if (!isEditingProfile) {
        const infoList = document.createElement('div');
        infoList.className = 'profile-info-list';
        [
          ['Nama Lengkap', effName],
          ['Username', effHandle],
          ['Peran', effRole],
          ['Instansi', effOrg],
          ['Motto Kartu', effMotto]
        ].forEach(([lbl, val]) => {
          const row = document.createElement('div');
          row.className = 'profile-info-row';
          const k = document.createElement('span');
          k.textContent = lbl;
          const v = document.createElement('strong');
          v.textContent = val;
          row.appendChild(k);
          row.appendChild(v);
          infoList.appendChild(row);
        });
        panel.appendChild(infoList);

        const viewActs = document.createElement('div');
        viewActs.style.display = 'flex';
        viewActs.style.gap = '10px';
        viewActs.style.flexWrap = 'wrap';

        const dlBtn = document.createElement('button');
        dlBtn.type = 'button';
        dlBtn.className = 'btn-pill btn-ghost';
        dlBtn.textContent = 'Unduh PNG';
        dlBtn.onclick = () => window.downloadLanyardPass?.();

        const csvBtn = document.createElement('button');
        csvBtn.type = 'button';
        csvBtn.className = 'btn-pill btn-ghost';
        csvBtn.textContent = 'Ekspor CSV';
        csvBtn.onclick = () => downloadBooksCSV();

        viewActs.appendChild(dlBtn);
        viewActs.appendChild(csvBtn);
        panel.appendChild(viewActs);

        window.mountProfileLanyard?.(currentUser, computeLocalStats(), enter);
        return;
      }

      const formGrid = document.createElement('form');
      formGrid.className = 'profile-form-grid';
      formGrid.setAttribute('autocomplete', 'off');

      const fields = [
        { id: 'profNameInput', key: 'displayName', label: 'Nama Kartu', max: 32, val: saved.displayName ?? (currentUser?.full_name || ''), ph: currentUser?.full_name || 'Nama lengkap' },
        { id: 'profHandleInput', key: 'handle', label: 'Username (@)', max: 22, val: saved.handle ?? (currentUser?.username || ''), ph: currentUser?.username || 'username' },
        { id: 'profRoleInput', key: 'roleTitle', label: 'Peran / Jabatan', max: 26, val: saved.roleTitle ?? (currentUser?.role || 'Member'), ph: 'Administrator / Kurator' },
        { id: 'profOrgInput', key: 'affiliation', label: 'Instansi / Komunitas', max: 34, val: saved.affiliation ?? 'Gin Books Katalog', ph: 'Contoh: Informatika Del' },
        { id: 'profMottoInput', key: 'motto', label: 'Motto Kartu', max: 48, span: true, val: saved.motto ?? 'Kurasi rapi, pengetahuan abadi.', ph: 'Motto singkat di bagian bawah kartu' }
      ];

      const draft = {};
      fields.forEach((f) => { draft[f.key] = f.val; });

      const pushDraft = () => {
        window.setLanyardProfileDraft?.({ ...draft });
      };

      fields.forEach((f) => {
        const wrap = document.createElement('div');
        wrap.className = 'form-group' + (f.span ? ' profile-form-span' : '');
        const lbl = document.createElement('label');
        lbl.setAttribute('for', f.id);
        lbl.textContent = f.label;
        const inp = document.createElement('input');
        inp.type = 'text';
        inp.id = f.id;
        inp.maxLength = f.max;
        inp.value = f.val;
        inp.placeholder = f.ph;
        inp.addEventListener('input', () => {
          draft[f.key] = inp.value;
          pushDraft();
        });
        wrap.appendChild(lbl);
        wrap.appendChild(inp);
        formGrid.appendChild(wrap);
      });

      const actRow = document.createElement('div');
      actRow.className = 'profile-form-span';
      actRow.style.display = 'flex';
      actRow.style.gap = '8px';
      actRow.style.flexWrap = 'wrap';
      actRow.style.marginTop = '4px';

      const saveBtn = document.createElement('button');
      saveBtn.type = 'submit';
      saveBtn.className = 'btn-pill btn-primary';
      saveBtn.textContent = 'Simpan';

      const cancelBtn = document.createElement('button');
      cancelBtn.type = 'button';
      cancelBtn.className = 'btn-pill btn-ghost';
      cancelBtn.textContent = 'Batal';
      cancelBtn.onclick = () => {
        isEditingProfile = false;
        window.setLanyardProfileDraft?.(readSavedCardProfile(currentUser));
        renderProfile(false);
      };

      const resetDataBtn = document.createElement('button');
      resetDataBtn.type = 'button';
      resetDataBtn.className = 'btn-pill btn-ghost';
      resetDataBtn.textContent = 'Reset Default';
      resetDataBtn.onclick = async () => {
        try { localStorage.removeItem(cardProfileStorageKey(currentUser)); } catch {}
        try {
          const res = await apiFetch(API_BASE + '/api/me/profile', {
            method: 'PUT',
            body: JSON.stringify({ full_name: currentUser?.full_name || '', card_handle: '', card_role: '', card_org: '', card_motto: '', avatar_data: (currentUser && currentUser.avatar_data) || '' })
          });
          if (res.ok) {
            const payload = await res.json().catch(() => ({}));
            if (payload.data) currentUser = payload.data;
          }
        } catch {}
        isEditingProfile = false;
        syncSidebarIdentity();
        window.resetLanyardIdentity?.();
        renderProfile(false);
        showToast('Data kartu dikembalikan ke profil akun');
      };

      actRow.appendChild(saveBtn);
      actRow.appendChild(cancelBtn);
      actRow.appendChild(resetDataBtn);
      formGrid.appendChild(actRow);

      formGrid.addEventListener('submit', async (e) => {
        e.preventDefault();
        try { localStorage.setItem(cardProfileStorageKey(currentUser), JSON.stringify(draft)); } catch {}
        try {
          const res = await apiFetch(API_BASE + '/api/me/profile', {
            method: 'PUT',
            body: JSON.stringify({
              full_name: draft.displayName || '',
              card_handle: draft.handle || '',
              card_role: draft.roleTitle || '',
              card_org: draft.affiliation || '',
              card_motto: draft.motto || '',
              avatar_data: (currentUser && currentUser.avatar_data) || ''
            })
          });
          if (res.ok) {
            const payload = await res.json().catch(() => ({}));
            if (payload.data) {
              currentUser = payload.data;
              syncProfileCacheFromServer(currentUser);
            }
          }
        } catch {}
        isEditingProfile = false;
        pushDraft();
        syncSidebarIdentity();
        window.nudgeLanyardCard?.();
        renderProfile(false);
        showToast('Identitas kartu Lanyard disimpan ke akun');
      });

      panel.appendChild(formGrid);
      window.mountProfileLanyard?.(currentUser, computeLocalStats(), enter);
    }

    function selectBook(id) {
      selectedBookId = id;
      renderCurrentView();
      renderPinnedFocus();
      renderDock();
    }

    function clearSelection() {
      selectedBookId = null;
      renderCurrentView();
      renderPinnedFocus();
      renderDock();
    }

    function renderDock() {
      const dock = document.getElementById('inspectorDock');
      const book = allBooks.find(b => b.id === selectedBookId);
      if (!book || activeView === 'settings') {
        dock.style.display = 'none';
        return;
      }
      dock.style.display = 'flex';
      document.getElementById('dockTitle').textContent = book.title;
      document.getElementById('dockSub').textContent = book.author + ' • ' + (book.category || 'Umum');
      document.getElementById('dockStockVal').textContent = (book.stock || 0) + ' pcs';

      const thumb = document.getElementById('dockThumb');
      thumb.innerHTML = '';
      const mini = createStaticSvg(INK_ARTWORKS[book.id % INK_ARTWORKS.length]);
      mini.setAttribute('width', '26');
      mini.setAttribute('height', '22');
      thumb.appendChild(mini);

      const bmBtn = document.getElementById('dockBookmarkBtn');
      bmBtn.className = 'icon-btn' + (book.is_bookmarked ? ' is-active' : '');
      bmBtn.onclick = () => toggleBookmark(book.id);

      const admin = isAdminUser();
      const stepper = dock.querySelector('.stepper');
      if (stepper) stepper.style.display = admin ? '' : 'none';
      document.getElementById('dockStockMinus').onclick = () => adjustStock(book.id, -1);
      document.getElementById('dockStockPlus').onclick = () => adjustStock(book.id, 1);
      const dockBorrowBtn = document.getElementById('dockBorrowBtn');
      if (dockBorrowBtn) {
        const borrowed = hasActiveLoanForBook(book.id);
        const canBorrow = (book.stock || 0) > 0 && !borrowed;
        dockBorrowBtn.style.display = (canBorrow || borrowed) ? 'inline-flex' : 'none';
        dockBorrowBtn.textContent = borrowed ? 'Dipinjam' : 'Pinjam';
        dockBorrowBtn.disabled = borrowed;
        dockBorrowBtn.onclick = () => { if (!borrowed) borrowBook(book.id); };
      }
      const dockPdfBtn = document.getElementById('dockPdfBtn');
      if (dockPdfBtn) {
        dockPdfBtn.style.display = book.pdf_name ? 'inline-flex' : 'none';
        dockPdfBtn.onclick = () => openBookPdf(book.id);
      }
      const dockEditBtn = document.getElementById('dockEditBtn');
      const dockDeleteBtn = document.getElementById('dockDeleteBtn');
      dockEditBtn.style.display = admin ? '' : 'none';
      dockDeleteBtn.style.display = admin ? '' : 'none';
      dockEditBtn.onclick = () => openEditModal(book);
      dockDeleteBtn.onclick = () => deleteBook(book.id);
    }

    async function toggleBookmark(id) {
      try {
        const res = await apiFetch(API_BASE + '/api/books/' + id + '/bookmark', {
          method: 'PATCH'
        });
        if (!res.ok) {
          showToast('Gagal mengubah bookmark', 'error');
          return;
        }
        const payload = await res.json();
        const updated = payload.data;
        allBooks = allBooks.map(b => (b.id === id ? updated : b));
        updateSidebarCounts();
        loadStats();
        renderCurrentView();
        renderDock();
        showToast(updated.is_bookmarked ? 'Ditambahkan ke Tersimpan' : 'Dihapus dari Tersimpan');
      } catch (err) {
        showToast('Koneksi gagal', 'error');
      }
    }

    async function adjustStock(id, delta) {
      try {
        const res = await apiFetch(API_BASE + '/api/books/' + id + '/stock', {
          method: 'PATCH',
          body: JSON.stringify({ delta })
        });
        const payload = await res.json().catch(() => ({}));
        if (!res.ok) {
          showToast(payload.message || 'Gagal mengubah stok', 'error');
          return;
        }
        const updated = payload.data;
        allBooks = allBooks.map(b => (b.id === id ? updated : b));
        updateSidebarCounts();
        loadStats();
        renderCurrentView();
        renderDock();
      } catch (err) {
        showToast('Koneksi gagal', 'error');
      }
    }

    function openAddModal() {
      document.getElementById('dialogTitle').textContent = 'Tambah Buku Baru';
      document.getElementById('formSubmitBtn').textContent = 'Simpan Buku';
      document.getElementById('formBookId').value = '';
      document.getElementById('formTitle').value = '';
      document.getElementById('formAuthor').value = '';
      document.getElementById('formCategory').value = '';
      document.getElementById('formISBN').value = '';
      document.getElementById('formYear').value = '';
      document.getElementById('formStock').value = '1';
      document.getElementById('formDesc').value = '';
      pendingRemovePdf = false;
      document.getElementById('formPdfInput').value = '';
      document.getElementById('formPdfStatus').textContent = 'Belum ada file PDF terlampir';
      document.getElementById('formPdfRemoveBtn').style.display = 'none';
      document.getElementById('bookDialog').showModal();
    }

    function openEditModal(book) {
      document.getElementById('dialogTitle').textContent = 'Edit Data Buku #' + book.id;
      document.getElementById('formSubmitBtn').textContent = 'Simpan Perubahan';
      document.getElementById('formBookId').value = book.id;
      document.getElementById('formTitle').value = book.title || '';
      document.getElementById('formAuthor').value = book.author || '';
      document.getElementById('formCategory').value = book.category || '';
      document.getElementById('formISBN').value = book.isbn || '';
      document.getElementById('formYear').value = book.publish_year > 0 ? book.publish_year : '';
      document.getElementById('formStock').value = book.stock != null ? book.stock : 0;
      document.getElementById('formDesc').value = book.description || '';
      pendingRemovePdf = false;
      document.getElementById('formPdfInput').value = '';
      if (book.pdf_name) {
        document.getElementById('formPdfStatus').textContent = 'Terlampir: ' + book.pdf_name + ' (' + formatPdfSize(book.pdf_size) + ')';
        document.getElementById('formPdfRemoveBtn').style.display = 'inline-flex';
      } else {
        document.getElementById('formPdfStatus').textContent = 'Belum ada file PDF terlampir';
        document.getElementById('formPdfRemoveBtn').style.display = 'none';
      }
      document.getElementById('bookDialog').showModal();
    }

    function closeBookDialog() {
      document.getElementById('bookDialog').close();
    }

    document.getElementById('formPdfInput').addEventListener('change', (e) => {
      const file = e.target.files && e.target.files[0];
      if (!file) return;
      const isPdf = file.type === 'application/pdf' || file.name.toLowerCase().endsWith('.pdf');
      if (!isPdf) {
        e.target.value = '';
        showToast('Hanya file dokumen .pdf yang diizinkan', 'error');
        return;
      }
      if (file.size > MAX_PDF_BYTES) {
        e.target.value = '';
        showToast('Ukuran file PDF maksimal 15 MB', 'error');
        return;
      }
      pendingRemovePdf = false;
      document.getElementById('formPdfStatus').textContent = 'Siap diunggah: ' + file.name + ' (' + formatPdfSize(file.size) + ')';
      document.getElementById('formPdfRemoveBtn').style.display = 'none';
    });

    document.getElementById('formPdfRemoveBtn').addEventListener('click', () => {
      pendingRemovePdf = true;
      document.getElementById('formPdfInput').value = '';
      document.getElementById('formPdfStatus').textContent = 'Lampiran PDF akan dihapus saat disimpan';
      document.getElementById('formPdfRemoveBtn').style.display = 'none';
    });

    function revokeCurrentPdfUrl() {
      if (currentPdfObjectUrl) {
        URL.revokeObjectURL(currentPdfObjectUrl);
        currentPdfObjectUrl = '';
      }
      const frame = document.getElementById('pdfFrame');
      if (frame) frame.src = 'about:blank';
    }

    function closePdfDialog() {
      const dialog = document.getElementById('pdfDialog');
      if (dialog && dialog.open) dialog.close();
      revokeCurrentPdfUrl();
    }

    document.getElementById('pdfDialog').addEventListener('close', () => {
      revokeCurrentPdfUrl();
    });

    async function downloadBookPdf(book) {
      try {
        const res = await apiFetch(API_BASE + '/api/books/' + book.id + '/pdf?download=1');
        if (!res.ok) {
          const err = await res.json().catch(() => ({}));
          showToast(err.message || 'Gagal mengunduh file PDF', 'error');
          return;
        }
        const blob = await res.blob();
        const url = URL.createObjectURL(new Blob([blob], { type: 'application/pdf' }));
        const link = document.createElement('a');
        link.href = url;
        link.download = book.pdf_name || ('buku-' + book.id + '.pdf');
        document.body.appendChild(link);
        link.click();
        link.remove();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
      } catch (err) {
        showToast('Koneksi gagal saat mengunduh PDF', 'error');
      }
    }

    async function deleteBookPdf(book) {
      const pdfDialog = document.getElementById('pdfDialog');
      const wasOpen = Boolean(pdfDialog && pdfDialog.open);
      if (wasOpen) closePdfDialog();
      const confirmed = await askConfirm('Hapus Lampiran PDF?', 'File PDF "' + (book.pdf_name || 'dokumen.pdf') + '" akan dihapus dari buku "' + book.title + '".', 'Hapus PDF', true);
      if (!confirmed) {
        if (wasOpen) openBookPdf(book.id);
        return;
      }
      try {
        const res = await apiFetch(API_BASE + '/api/books/' + book.id + '/pdf', {
          method: 'DELETE'
        });
        if (!res.ok) {
          const err = await res.json().catch(() => ({}));
          showToast(err.message || 'Gagal menghapus PDF', 'error');
          return;
        }
        showToast('Lampiran PDF berhasil dihapus');
        await loadBooks(document.getElementById('searchInput').value.trim());
      } catch (err) {
        showToast('Koneksi gagal saat menghapus PDF', 'error');
      }
    }

    async function openBookPdf(bookId) {
      const book = allBooks.find(b => b.id === bookId);
      if (!book || !book.pdf_name) return;
      try {
        const res = await apiFetch(API_BASE + '/api/books/' + book.id + '/pdf');
        if (!res.ok) {
          const err = await res.json().catch(() => ({}));
          showToast(err.message || 'Gagal membuka file PDF', 'error');
          return;
        }
        const blob = await res.blob();
        revokeCurrentPdfUrl();
        const url = URL.createObjectURL(new Blob([blob], { type: 'application/pdf' }));
        currentPdfObjectUrl = url;
        document.getElementById('pdfDialogTitle').textContent = book.title;
        document.getElementById('pdfDialogSub').textContent = book.pdf_name;
        document.getElementById('pdfDialogInfo').textContent = 'Ukuran ' + formatPdfSize(book.pdf_size || blob.size);
        document.getElementById('pdfOpenTabBtn').onclick = () => {
          if (currentPdfObjectUrl) window.open(currentPdfObjectUrl, '_blank', 'noopener');
        };
        document.getElementById('pdfDownloadBtn').onclick = () => downloadBookPdf(book);
        document.getElementById('pdfDeleteBtn').onclick = () => deleteBookPdf(book);
        document.getElementById('pdfReplaceBtn').onclick = () => {
          closePdfDialog();
          openEditModal(book);
        };
        const pdfDialog = document.getElementById('pdfDialog');
        if (!pdfDialog.open) pdfDialog.showModal();
        // Set iframe src after dialog enters layout so Chromium PDF plugin initializes at full bounds.
        requestAnimationFrame(() => {
          if (currentPdfObjectUrl === url && pdfDialog.open) {
            document.getElementById('pdfFrame').src = url;
          }
        });
      } catch (err) {
        showToast('Koneksi gagal saat memuat PDF', 'error');
      }
    }

    if (!('closedBy' in HTMLDialogElement.prototype)) {
      const outsideDialog = (e, dialog) => {
        const r = dialog.getBoundingClientRect();
        return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
      };
      document.querySelectorAll('dialog[closedby="any"]').forEach((dialog) => {
        let pressedOutside = false;
        dialog.addEventListener('pointerdown', (e) => { pressedOutside = outsideDialog(e, dialog); });
        dialog.addEventListener('pointerup', (e) => { if (pressedOutside && outsideDialog(e, dialog)) dialog.close(); });
      });
    }

    document.getElementById('bookForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const id = document.getElementById('formBookId').value;
      const body = {
        title: document.getElementById('formTitle').value.trim(),
        author: document.getElementById('formAuthor').value.trim(),
        category: document.getElementById('formCategory').value.trim(),
        isbn: document.getElementById('formISBN').value.trim(),
        publish_year: parseInt(document.getElementById('formYear').value, 10) || 0,
        stock: parseInt(document.getElementById('formStock').value, 10) || 0,
        description: document.getElementById('formDesc').value.trim()
      };

      const isEdit = Boolean(id);
      const url = API_BASE + (isEdit ? '/api/books/' + id : '/api/books');
      const method = isEdit ? 'PUT' : 'POST';

      try {
        const res = await apiFetch(url, {
          method,
          body: JSON.stringify(body)
        });
        if (!res.ok) {
          const err = await res.json().catch(() => ({}));
          const msg = isEdit ? (err.message || 'Gagal memperbarui buku') : (err.message || 'Gagal menambah buku');
          showToast(msg, 'error');
          return;
        }

        const savedPayload = await res.json().catch(() => ({}));
        const savedId = (savedPayload.data && savedPayload.data.id) || id;
        const pdfFile = document.getElementById('formPdfInput').files[0];

        if (pdfFile && savedId) {
          const fd = new FormData();
          fd.append('pdf', pdfFile);
          const upRes = await apiFetch(API_BASE + '/api/books/' + savedId + '/pdf', {
            method: 'POST',
            body: fd
          });
          if (!upRes.ok) {
            const upErr = await upRes.json().catch(() => ({}));
            showToast(upErr.message || 'Buku tersimpan, tetapi gagal mengunggah file PDF', 'error');
            closeBookDialog();
            loadBooks(document.getElementById('searchInput').value.trim());
            return;
          }
        } else if (isEdit && pendingRemovePdf && savedId) {
          await apiFetch(API_BASE + '/api/books/' + savedId + '/pdf', {
            method: 'DELETE'
          });
        }

        showToast(
          pdfFile
            ? (isEdit ? 'Buku #' + savedId + ' & file PDF berhasil disimpan!' : 'Buku & file PDF berhasil ditambahkan!')
            : (isEdit ? 'Buku #' + id + ' berhasil diperbarui!' : 'Buku berhasil ditambahkan!')
        );
        closeBookDialog();
        loadBooks(document.getElementById('searchInput').value.trim());
      } catch (err) {
        showToast('Koneksi gagal', 'error');
      }
    });

    async function deleteBook(id) {
      const book = allBooks.find(b => b.id === id);
      const label = book ? '"' + book.title + '"' : 'buku #' + id;
      const confirmed = await askConfirm('Hapus Buku?', 'Apakah Anda yakin ingin menghapus ' + label + ' dari koleksi?', 'Hapus Buku', true);
      if (!confirmed) return;
      try {
        const res = await apiFetch(API_BASE + '/api/books/' + id, {
          method: 'DELETE'
        });
        if (res.status === 204) {
          showToast('Buku #' + id + ' berhasil dihapus!');
          loadBooks(document.getElementById('searchInput').value.trim());
        } else {
          showToast('Gagal menghapus buku', 'error');
        }
      } catch (err) {
        showToast('Koneksi gagal', 'error');
      }
    }

    function syncClearBtn() {
      const btn = document.getElementById('clearSearchBtn');
      const inp = document.getElementById('searchInput');
      if (btn && inp) btn.classList.toggle('is-visible', inp.value.trim().length > 0);
    }

    function searchBooks() {
      const q = document.getElementById('searchInput').value.trim();
      syncClearBtn();
      loadBooks(q);
    }

    function resetSearch() {
      document.getElementById('searchInput').value = '';
      syncClearBtn();
      activeCategory = 'Semua';
      activeSort = '';
      const sortEl = document.getElementById('sortSelect');
      if (sortEl) sortEl.value = '';
      loadBooks();
    }

    document.getElementById('sortSelect').addEventListener('change', (e) => {
      activeSort = e.target.value;
      loadBooks(document.getElementById('searchInput').value.trim());
    });

    const searchInputEl = document.getElementById('searchInput');
    searchInputEl.addEventListener('input', syncClearBtn);
    searchInputEl.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        searchBooks();
      }
    });

    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') toggleSidebar(false);
      if (e.key === '/' && !e.metaKey && !e.ctrlKey && !e.altKey) {
        const tag = document.activeElement && document.activeElement.tagName;
        if (tag !== 'INPUT' && tag !== 'TEXTAREA' && tag !== 'SELECT') {
          e.preventDefault();
          searchInputEl.focus();
        }
      }
    });

    (function initMotionAndParallax() {
      const topbar = document.querySelector('.topbar');
      const heroGrid = document.getElementById('heroGrid');
      const cardsGrid = document.getElementById('cardsGrid');
      const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
      const supportsFineHover = window.matchMedia('(hover: hover) and (pointer: fine)').matches;
      const nativeScrollProgress = typeof CSS !== 'undefined' && CSS.supports && CSS.supports('animation-timeline', 'scroll()');

      let targetY = window.scrollY || window.pageYOffset || 0;
      let currentY = targetY;
      let scrollLoopId = null;

      function updateScrollFrames() {
        if (topbar) topbar.classList.toggle('is-scrolled', targetY > 16);
        if (!nativeScrollProgress) {
          const maxScroll = Math.max(1, document.documentElement.scrollHeight - window.innerHeight);
          document.documentElement.style.setProperty('--scroll-pct', Math.min(1, Math.max(0, targetY / maxScroll)).toFixed(4));
        }

        if (!reduced) {
          currentY += (targetY - currentY) * 0.16;
          if (Math.abs(targetY - currentY) < 0.25) currentY = targetY;

          document.documentElement.style.setProperty('--scroll-y', currentY.toFixed(1));
          document.documentElement.style.setProperty('--scroll-lerp', Math.min(480, currentY).toFixed(1));

          const wideColumns = supportsFineHover && window.innerWidth > 860;
          if (wideColumns) {
            document.querySelectorAll('.parallax-card').forEach((card, idx) => {
              const rect = card.getBoundingClientRect();
              const centerOffset = (rect.top + rect.height / 2) - window.innerHeight / 2;
              const depth = ((idx % 3) - 1) * 0.05;
              const shift = Math.max(-22, Math.min(22, centerOffset * depth));
              card.style.setProperty('--card-py', shift.toFixed(1) + 'px');
            });

            document.querySelectorAll('.book-card').forEach(card => {
              const rect = card.getBoundingClientRect();
              const centerOffset = (rect.top + rect.height / 2) - window.innerHeight / 2;
              const dir = card.dataset.col === '1' ? 0.045 : -0.045;
              const shift = Math.max(-20, Math.min(20, centerOffset * dir));
              card.style.setProperty('--col-py', shift.toFixed(1) + 'px');
            });
          } else {
            document.querySelectorAll('.book-card').forEach(card => {
              card.style.setProperty('--col-py', '0px');
            });
          }
        }

        if (!reduced && Math.abs(targetY - currentY) > 0.25) {
          scrollLoopId = requestAnimationFrame(updateScrollFrames);
        } else {
          scrollLoopId = null;
        }
      }

      function scheduleScroll() {
        targetY = window.scrollY || window.pageYOffset || 0;
        if (!scrollLoopId) scrollLoopId = requestAnimationFrame(updateScrollFrames);
      }

      window.addEventListener('scroll', scheduleScroll, { passive: true });
      window.addEventListener('resize', scheduleScroll, { passive: true });
      scheduleScroll();

      if (!reduced && supportsFineHover) {
        window.addEventListener('pointermove', (e) => {
          const gx = ((e.clientX / Math.max(1, window.innerWidth)) - 0.5) * 16;
          const gy = ((e.clientY / Math.max(1, window.innerHeight)) - 0.5) * 16;
          document.documentElement.style.setProperty('--global-px', gx.toFixed(1) + 'px');
          document.documentElement.style.setProperty('--global-py', gy.toFixed(1) + 'px');
        }, { passive: true });
      }

      if (!reduced && supportsFineHover && heroGrid) {
        heroGrid.addEventListener('pointermove', (e) => {
          const card = e.target.closest('.hero-card');
          if (!card) return;
          const rect = card.getBoundingClientRect();
          const nx = ((e.clientX - rect.left) / rect.width) - 0.5;
          const ny = ((e.clientY - rect.top) / rect.height) - 0.5;
          card.style.setProperty('--hx', (nx * 16).toFixed(1) + 'px');
          card.style.setProperty('--hy', (ny * 14).toFixed(1) + 'px');
          card.style.setProperty('--mx', (e.clientX - rect.left).toFixed(1) + 'px');
          card.style.setProperty('--my', (e.clientY - rect.top).toFixed(1) + 'px');
        });
        heroGrid.addEventListener('pointerleave', () => {
          heroGrid.querySelectorAll('.hero-card').forEach(c => {
            c.style.setProperty('--hx', '0px');
            c.style.setProperty('--hy', '0px');
          });
        });
      }

      if (!reduced && supportsFineHover && cardsGrid) {
        let activeHoveredCard = null;
        cardsGrid.addEventListener('pointermove', (e) => {
          const card = e.target.closest('.book-card');
          if (activeHoveredCard && activeHoveredCard !== card) {
            const prev = activeHoveredCard.querySelector('.book-card-surface');
            if (prev) {
              prev.style.setProperty('--cx', '0px');
              prev.style.setProperty('--cy', '0px');
              prev.style.setProperty('--rx', '0deg');
              prev.style.setProperty('--ry', '0deg');
            }
          }
          activeHoveredCard = card;
          if (!card) return;
          const surface = card.querySelector('.book-card-surface');
          if (!surface) return;
          const rect = card.getBoundingClientRect();
          const nx = ((e.clientX - rect.left) / rect.width) - 0.5;
          const ny = ((e.clientY - rect.top) / rect.height) - 0.5;
          surface.style.setProperty('--cx', (nx * 14).toFixed(1) + 'px');
          surface.style.setProperty('--cy', (ny * 12).toFixed(1) + 'px');
          surface.style.setProperty('--rx', (ny * -8).toFixed(2) + 'deg');
          surface.style.setProperty('--ry', (nx * 8).toFixed(2) + 'deg');
          surface.style.setProperty('--mx', (e.clientX - rect.left).toFixed(1) + 'px');
          surface.style.setProperty('--my', (e.clientY - rect.top).toFixed(1) + 'px');
        });
        cardsGrid.addEventListener('pointerleave', () => {
          cardsGrid.querySelectorAll('.book-card-surface').forEach(s => {
            s.style.setProperty('--cx', '0px');
            s.style.setProperty('--cy', '0px');
            s.style.setProperty('--rx', '0deg');
            s.style.setProperty('--ry', '0deg');
          });
          activeHoveredCard = null;
        });
      }
    })();

    checkAuth().then(isLoggedIn => {
      if (isLoggedIn) {
        loadBooks();
        loadLoans();
      }
    });
    document.getElementById('sidebarBackdrop')?.addEventListener('click', () => toggleSidebar(false));
    document.querySelectorAll('.nav-btn[data-view], .mobile-nav-btn[data-view]').forEach((btn) => {
      btn.addEventListener('click', () => switchView(btn.dataset.view));
    });
    document.getElementById('sidebarUserChip')?.addEventListener('click', () => switchView('settings'));
    document.getElementById('mobileProfileBtn')?.addEventListener('click', () => switchView('settings'));
    document.getElementById('logoutBtn')?.addEventListener('click', logout);
    document.getElementById('mobileMenuBtn')?.addEventListener('click', () => toggleSidebar());
    document.getElementById('clearSearchBtn')?.addEventListener('click', resetSearch);
    document.getElementById('searchGoBtn')?.addEventListener('click', searchBooks);
    document.getElementById('topbarAddBtn')?.addEventListener('click', openAddModal);
    document.getElementById('mobileNavAddBtn')?.addEventListener('click', openAddModal);
    document.getElementById('railCsvBtn')?.addEventListener('click', downloadBooksCSV);
    document.getElementById('highlightsLibraryLink')?.addEventListener('click', () => switchView('library'));
    document.getElementById('cardsLibraryLink')?.addEventListener('click', () => switchView('library'));
    document.getElementById('dockCloseBtn')?.addEventListener('click', clearSelection);
    document.getElementById('bookDialogCloseBtn')?.addEventListener('click', closeBookDialog);
    document.getElementById('bookDialogCancelBtn')?.addEventListener('click', closeBookDialog);
    document.getElementById('pdfDialogCloseBtn')?.addEventListener('click', closePdfDialog);
