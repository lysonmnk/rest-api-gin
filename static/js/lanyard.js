(() => {
      const CARD_W = 1.6;
      const CARD_H = 2.25;
      const CARD_RADIUS = 0.14;
      const THICKNESS = 0.018;
      const BEVEL = 0.007;
      const JOINTS = 4;
      const NODE_WEIGHT = 1 / 0.05;
      const MAX_STEP = 1 / 960;
      const ITERATIONS = 2;
      const SAMPLES = 72;
      const FOV = 24;
      const STRAP_WIDTH = 0.24;
      const RING_RADIUS = 0.095;
      const RING_TUBE = 0.0135;
      const EYELET_RADIUS = 0.036;
      const CLAMP_BODY = 0.15;
      const FACE_WIDTH = 1024;
      const FACE_HEIGHT = Math.round((FACE_WIDTH * CARD_H) / CARD_W);
      const BAND_COLUMNS = [0, 0.07, 0.93, 1];
      const BAND_BEND = [-0.95, -0.28, 0.28, 0.95];
      const FLIP_SPIN = 9;

      const FINISHES = {
        glossy: { roughness: 0.36, metalness: 0, clearcoat: 1, clearcoatRoughness: 0.06, foil: 0, anisotropy: 0 },
        holographic: { roughness: 0.28, metalness: 0, clearcoat: 1, clearcoatRoughness: 0.04, foil: 1, anisotropy: 0 },
        matte: { roughness: 0.85, metalness: 0, clearcoat: 0, clearcoatRoughness: 0.6, foil: 0, anisotropy: 0 }
      };
      const METALS = {
        silver: { color: '#d9dce2', roughness: 0.16 },
        gold: { color: '#e4b965', roughness: 0.2 },
        graphite: { color: '#4d4f55', roughness: 0.28 }
      };

      const FOIL_VERTEX_HEAD = `varying vec2 vFoilUv; varying vec3 vFoilX; varying vec3 vFoilY;`;
      const FOIL_VERTEX_BODY = `vFoilUv = uv; vFoilX = normalize((modelViewMatrix * vec4(1.0, 0.0, 0.0, 0.0)).xyz); vFoilY = normalize((modelViewMatrix * vec4(0.0, 1.0, 0.0, 0.0)).xyz);`;
      const FOIL_FRAGMENT_HEAD = `
        uniform float foilStrength; uniform float foilAspect;
        uniform vec3 foilKey; uniform vec3 foilFill; uniform vec3 foilTop;
        varying vec2 vFoilUv; varying vec3 vFoilX; varying vec3 vFoilY;
        float foilHash(vec2 p) { p = fract(p * vec2(234.34, 435.345)); p += dot(p, p + 34.23); return fract(p.x * p.y); }
        float foilBump(float t, float c, float w) { float x = (t - c) / w; return max(0.0, 1.0 - x * x); }
        vec3 foilSpectrum(float t) { return vec3(foilBump(t, 0.82, 0.32) + 0.4 * foilBump(t, 0.02, 0.12), foilBump(t, 0.5, 0.26), foilBump(t, 0.18, 0.24)); }
        vec3 foilGrating(float u, float spacing) {
          vec3 color = vec3(0.0);
          for (int m = 1; m <= 2; m++) { float ord = float(m); color += foilSpectrum((spacing * abs(u) / ord - 0.38) / 0.32) / ord; }
          return color;
        }
        vec3 foilShard(vec2 p) {
          vec2 base = floor(p); float best = 9.0; float edge = 9.0; vec2 id = base;
          for (int j = -1; j <= 1; j++) {
            for (int i = -1; i <= 1; i++) {
              vec2 cell = base + vec2(float(i), float(j));
              vec2 site = cell + vec2(foilHash(cell), foilHash(cell + 7.31)) * 0.9 + 0.05;
              float d = length(site - p);
              if (d < best) { edge = best; best = d; id = cell; } else if (d < edge) { edge = d; }
            }
          }
          return vec3(foilHash(id + 3.17), foilHash(id + 11.73), edge - best);
        }
      `;
      const FOIL_FRAGMENT_BODY = `
        if (foilStrength > 0.0) {
          vec3 foilView = normalize(vViewPosition);
          vec3 foilNormal = normalize(normal);
          vec2 foilP = vec2(vFoilUv.x, vFoilUv.y * foilAspect);
          vec3 shard = foilShard(foilP * 26.0);
          vec2 ray = foilP - vec2(-1.6, 2.6 * foilAspect);
          float angle = atan(ray.y, ray.x) + (shard.x - 0.5) * 0.16;
          vec3 grating = normalize(vFoilX * cos(angle) + vFoilY * sin(angle));
          float spacing = 1.7 * (0.95 + shard.y * 0.1);
          vec3 rainbow = foilGrating(dot(foilKey + foilView, grating), spacing) + 0.6 * foilGrating(dot(foilTop + foilView, grating), spacing);
          rainbow *= 0.8 + 0.2 * smoothstep(0.0, 0.04, shard.z);
          rainbow = max(rainbow - 0.35 * min(rainbow.r, min(rainbow.g, rainbow.b)), 0.0);
          vec2 grid = foilP * 64.0; vec2 cell = floor(grid);
          vec2 jitter = vec2(foilHash(cell + 1.7), foilHash(cell + 9.2));
          float flake = smoothstep(0.32, 0.06, length(fract(grid) - jitter * 0.6 - 0.2)) * step(0.45, foilHash(cell + 4.4));
          vec3 facet = normalize(foilNormal + (vFoilX * (jitter.x - 0.5) + vFoilY * (jitter.y - 0.5)) * 0.8);
          float glint = pow(max(dot(reflect(-foilKey, facet), foilView), 0.0), 28.0) + 0.7 * pow(max(dot(reflect(-foilTop, facet), foilView), 0.0), 28.0);
          float fine = 1.0 - smoothstep(0.35, 0.9, max(fwidth(grid.x), fwidth(grid.y)));
          vec3 sparkle = flake * glint * fine * (vec3(0.7) + foilGrating(dot(foilKey + foilView, grating) + jitter.x * 0.4, spacing));
          float ink = dot(diffuseColor.rgb, vec3(0.2126, 0.7152, 0.0722));
          float foil = foilStrength * (0.08 + 0.92 * smoothstep(0.04, 0.7, ink));
          float facing = clamp(dot(foilNormal, foilView), 0.0, 1.0);
          float tint = clamp(dot(rainbow, vec3(0.4)), 0.0, 1.0);
          outgoingLight = outgoingLight * (1.0 - foil * (0.3 + 0.32 * tint)) + (rainbow * 0.62 * (0.4 + 0.6 * facing) + sparkle * 1.6) * foil;
        }
      `;

      const state = {
        theme: 'editorial',
        finish: 'glossy',
        metal: 'silver',
        user: null,
        stats: null,
        photoImg: null,
        photoMeta: { zoom: 1, offsetX: 0, offsetY: 0 },
        cardProfile: {},
        photoFraming: false
      };
      const LANYARD_THEMES = {
        editorial: { edge: '#EAE6DB', backBg: '#141417', qrRing: '#C6F432', backAccent: '#C6F432', backText: '#A1A1AA', backValid: '#FAFAFA' },
        noir: { edge: '#1C1C22', backBg: '#09090B', qrRing: '#FAD337', backAccent: '#FAD337', backText: '#A1A1AA', backValid: '#FAFAFA' },
        creator: { edge: '#DDD3EC', backBg: '#EAE2F4', qrRing: '#1D7BE0', backAccent: '#1D7BE0', backText: '#3F3D56', backValid: '#111113' },
        retro: { edge: '#264FA3', backBg: '#FAF0DC', qrRing: '#1C6B48', backAccent: '#1C6B48', backText: '#111113', backValid: '#1C6B48' }
      };
      let threeLibPromise = null;
      let activeController = null;
      const latestFrontCanvas = document.createElement('canvas');
      latestFrontCanvas.width = FACE_WIDTH;
      latestFrontCanvas.height = FACE_HEIGHT;

      const clampNum = (v, lo, hi) => Math.min(hi, Math.max(lo, v));

      const hashCode = (str) => {
        let h = 2166136261;
        for (let i = 0; i < str.length; i++) {
          h ^= str.charCodeAt(i);
          h = Math.imul(h, 16777619);
        }
        return h >>> 0;
      };

      const memberIdFor = (user) => {
        const u = (user && user.username) || 'reader';
        return 'GB-2026-' + String((hashCode(u) % 9000) + 1000);
      };

      const photoKeyFor = (user) => 'gin_books_lanyard_photo_' + ((user && user.username) || 'default');
      const photoMetaKeyFor = (user) => 'gin_books_lanyard_photo_meta_' + ((user && user.username) || 'default');
      const cardProfileKeyFor = (user) => 'gin_books_card_profile_' + ((user && user.username) || 'default');

      const getEffectiveIdentity = (user) => {
        const cp = state.cardProfile || {};
        const baseName = (user && user.full_name) || (user && user.username) || 'Pembaca Gin Books';
        const baseHandle = (user && user.username) || 'user';
        const baseRole = (user && user.role) || 'Member';
        const rawHandle = String(cp.handle || '').trim().replace(/^@+/, '') || baseHandle;
        return {
          fullName: String(cp.displayName || '').trim() || baseName,
          handle: '@' + rawHandle,
          role: (String(cp.roleTitle || '').trim() || baseRole).toUpperCase(),
          affiliation: String(cp.affiliation || '').trim() || 'Gin Books Katalog',
          motto: String(cp.motto || '').trim() || 'Kurasi rapi, pengetahuan abadi.'
        };
      };

      const splitTwoLines = (text, maxLine = 17) => {
        const words = String(text || '').trim().split(/\s+/).filter(Boolean);
        if (!words.length) return ['Kurasi rapi,', 'pengetahuan abadi.'];
        let a = '';
        let b = '';
        for (const w of words) {
          if (!b && (a ? a + ' ' + w : w).length <= maxLine) a = a ? a + ' ' + w : w;
          else b = b ? b + ' ' + w : w;
        }
        return [a || words[0].slice(0, maxLine), b.slice(0, 22)];
      };

      const loadStoredCardProfile = (user) => {
        try {
          const raw = localStorage.getItem(cardProfileKeyFor(user));
          state.cardProfile = raw ? (JSON.parse(raw) || {}) : {};
        } catch {
          state.cardProfile = {};
        }
      };

      const loadStoredPhotoMeta = (user) => {
        try {
          const raw = localStorage.getItem(photoMetaKeyFor(user));
          const parsed = raw ? JSON.parse(raw) : null;
          state.photoMeta = {
            zoom: clampNum(Number(parsed?.zoom) || 1, 1, 2.6),
            offsetX: clampNum(Number(parsed?.offsetX) || 0, -100, 100),
            offsetY: clampNum(Number(parsed?.offsetY) || 0, -100, 100)
          };
        } catch {
          state.photoMeta = { zoom: 1, offsetX: 0, offsetY: 0 };
        }
      };

      const savePhotoMeta = () => {
        try { localStorage.setItem(photoMetaKeyFor(state.user), JSON.stringify(state.photoMeta)); } catch {}
      };

      const loadStoredPhoto = (user) => {
        try {
          const dataUrl = (user && user.avatar_data) || localStorage.getItem(photoKeyFor(user));
          if (!dataUrl) { state.photoImg = null; syncPhotoControlsUI?.(); return; }
          const img = new Image();
          img.onload = () => {
            state.photoImg = img;
            syncPhotoControlsUI?.();
            activeController?.update();
          };
          img.src = dataUrl;
        } catch {
          state.photoImg = null;
        }
      };

      const drawApertureG = (ctx, x, y, size, mainCol = '#FAFAFA', foldCol = '#FAD337') => {
        ctx.save();
        ctx.translate(x, y);
        const s = size / 256;
        ctx.scale(s, s);
        const gPath = new Path2D('M 122 34 A 100 100 0 0 1 208.6 84 L 165.3 109 A 50 50 0 1 0 170.3 147 H 122 V 114 H 220 A 100 100 0 0 1 222 134 A 100 100 0 1 1 122 34 Z');
        const foldPath = new Path2D('M 186 24 H 226 A 8 8 0 0 1 234 32 V 72 L 186 24 Z');
        ctx.fillStyle = mainCol;
        ctx.fill(gPath);
        ctx.fillStyle = foldCol;
        ctx.fill(foldPath);
        ctx.restore();
      };

      const drawVectorAvatar = (ctx, cx, bottomY, scale, shirtCol, bookCol) => {
        ctx.save();
        ctx.translate(cx, bottomY);
        ctx.scale(scale, scale);
        ctx.lineWidth = 6;
        ctx.strokeStyle = '#111113';
        ctx.fillStyle = shirtCol;
        ctx.beginPath();
        ctx.arc(0, 14, 124, Math.PI, 0);
        ctx.fill();
        ctx.stroke();

        ctx.fillStyle = '#FAFAFA';
        ctx.beginPath();
        ctx.arc(0, -170, 64, 0, Math.PI * 2);
        ctx.fill();
        ctx.stroke();

        ctx.lineWidth = 5;
        ctx.beginPath();
        ctx.arc(-22, -174, 16, 0, Math.PI * 2);
        ctx.arc(22, -174, 16, 0, Math.PI * 2);
        ctx.stroke();
        ctx.beginPath();
        ctx.moveTo(-6, -174); ctx.lineTo(6, -174);
        ctx.stroke();

        ctx.fillStyle = '#111113';
        ctx.beginPath();
        ctx.arc(-22, -174, 5, 0, Math.PI * 2);
        ctx.arc(22, -174, 5, 0, Math.PI * 2);
        ctx.fill();

        ctx.beginPath();
        ctx.arc(0, -154, 13, 0.15 * Math.PI, 0.85 * Math.PI);
        ctx.stroke();

        ctx.fillStyle = bookCol;
        ctx.beginPath();
        ctx.roundRect(-54, -84, 108, 76, 12);
        ctx.fill();
        ctx.stroke();
        ctx.beginPath();
        ctx.moveTo(0, -84); ctx.lineTo(0, -8);
        ctx.stroke();
        ctx.restore();
      };

      const drawPortraitSubject = (ctx, x, y, width, height, opts = {}) => {
        if (state.photoImg) {
          ctx.save();
          if (opts.grayscale) ctx.filter = 'grayscale(1) contrast(1.18)';
          const img = state.photoImg;
          const zoom = clampNum(Number(state.photoMeta?.zoom) || 1, 1, 2.6);
          const ox = clampNum(Number(state.photoMeta?.offsetX) || 0, -100, 100) / 100;
          const oy = clampNum(Number(state.photoMeta?.offsetY) || 0, -100, 100) / 100;
          const sc = Math.max(width / img.width, height / img.height) * zoom;
          const dw = img.width * sc;
          const dh = img.height * sc;
          const slackX = Math.max(0, (dw - width) / 2);
          const slackY = Math.max(0, (dh - height) / 2);
          const dx = x + (width - dw) / 2 + ox * slackX;
          const dy = y + (height - dh) / 2 + oy * slackY;
          ctx.drawImage(img, dx, dy, dw, dh);
          ctx.restore();
          return;
        }
        drawVectorAvatar(ctx, x + width / 2, y + height, Math.min(width, height) / 295, opts.shirt || '#F15A24', opts.book || '#2DD4BF');
      };

      const drawSunburstRays = (ctx, cx, cy, outerR, rays, colA, colB) => {
        ctx.fillStyle = colA;
        ctx.fillRect(0, 0, cx * 2, cy * 2);
        ctx.fillStyle = colB;
        const step = (Math.PI * 2) / rays;
        for (let i = 0; i < rays; i += 2) {
          const a0 = i * step;
          const a1 = a0 + step;
          ctx.beginPath();
          ctx.moveTo(cx, cy);
          ctx.lineTo(cx + Math.cos(a0) * outerR, cy + Math.sin(a0) * outerR);
          ctx.lineTo(cx + Math.cos(a1) * outerR, cy + Math.sin(a1) * outerR);
          ctx.closePath();
          ctx.fill();
        }
      };

      const paintFrontFace = (canvas, user) => {
        const w = canvas.width;
        const h = canvas.height;
        const ctx = canvas.getContext('2d');
        if (!ctx) return;

        const id = getEffectiveIdentity(user);
        const fullName = id.fullName;
        const uname = id.handle;
        const role = id.role;
        const affiliation = id.affiliation;
        const mottoLines = splitTwoLines(id.motto, 17);
        const stats = state.stats || {};
        const totalBooks = stats.total_books ?? 0;
        const totalStock = stats.total_stock ?? 0;

        if (state.theme === 'noir') {
          // Reference #2: Bold obsidian card, vertical cropped yellow GIN typography, dramatic photo + diagonal nameplate cut
          ctx.fillStyle = '#09090B';
          ctx.fillRect(0, 0, w, h);

          // Giant vertical cropped yellow title on left edge
          ctx.save();
          ctx.translate(154, h - 110);
          ctx.rotate(-Math.PI / 2);
          ctx.fillStyle = '#FAD337';
          ctx.font = '800 245px "Bricolage Grotesque", "Outfit", sans-serif';
          ctx.textAlign = 'left';
          ctx.fillText('BOOKS', 0, 0);
          ctx.restore();

          // Framed upper portrait spanning center-right
          const px = 212;
          const py = 178;
          const pw = w - px - 68;
          const ph = 780;
          ctx.save();
          ctx.beginPath();
          ctx.roundRect(px, py, pw, ph, 34);
          ctx.clip();
          ctx.fillStyle = '#18181F';
          ctx.fillRect(px, py, pw, ph);
          drawPortraitSubject(ctx, px, py, pw, ph, { grayscale: true, shirt: '#FAD337', book: '#FAFAFA' });
          ctx.restore();

          // Diagonal dark footer wedge outlined in yellow (inspired cleanly by Ref #2)
          ctx.beginPath();
          ctx.moveTo(280, h);
          ctx.lineTo(395, 920);
          ctx.quadraticCurveTo(420, 868, 480, 858);
          ctx.lineTo(w, 770);
          ctx.lineTo(w, h);
          ctx.closePath();
          ctx.fillStyle = '#09090B';
          ctx.fill();
          ctx.lineWidth = 4;
          ctx.strokeStyle = '#FAD337';
          ctx.stroke();

          // Nameplate bottom right
          ctx.textAlign = 'right';
          const parts = fullName.split(/\s+/).filter(Boolean);
          const line1 = parts[0] || fullName;
          const line2 = parts.slice(1).join(' ') || uname;
          ctx.fillStyle = '#FAFAFA';
          ctx.font = '800 66px "Bricolage Grotesque", "Outfit", sans-serif';
          ctx.fillText(line1.slice(0, 13), w - 68, 1080);
          ctx.fillStyle = '#FAD337';
          ctx.fillText(line2.slice(0, 14), w - 68, 1154);

          ctx.fillStyle = '#FAD337';
          ctx.fillRect(w - 280, 1184, 212, 4);

          ctx.fillStyle = '#D4D4D8';
          ctx.font = '600 28px "JetBrains Mono", monospace';
          ctx.fillText(role.slice(0, 18), w - 68, 1244);
          ctx.fillStyle = '#A1A1AA';
          ctx.font = '500 22px "JetBrains Mono", monospace';
          ctx.fillText(memberIdFor(user) + ' · ' + affiliation.slice(0, 14), w - 68, 1288);

          drawApertureG(ctx, 74, 74, 72, '#FAFAFA', '#FAD337');
        } else if (state.theme === 'creator') {
          // Reference #3: Soft lilac pastel card, bold heading, torn electric-blue photo block + swooshes, stat pills
          ctx.fillStyle = '#EAE2F4';
          ctx.fillRect(0, 0, w, h);

          // Decorative organic corner shapes
          ctx.fillStyle = '#D48166';
          ctx.beginPath();
          ctx.arc(w - 90, 40, 120, 0, Math.PI * 2);
          ctx.fill();
          ctx.fillStyle = '#8066C4';
          ctx.beginPath();
          ctx.arc(w - 50, h - 20, 135, 0, Math.PI * 2);
          ctx.fill();

          // Orange playful squiggle top-left
          ctx.strokeStyle = '#F15A24';
          ctx.lineWidth = 14;
          ctx.lineCap = 'round';
          ctx.beginPath();
          ctx.moveTo(64, 150);
          ctx.bezierCurveTo(130, 80, 180, 185, 256, 110);
          ctx.stroke();

          drawApertureG(ctx, w - 126, 70, 62, '#111113', '#FAD337');

          // Bold stacked title + pink badge
          ctx.textAlign = 'left';
          ctx.fillStyle = '#18181B';
          ctx.font = '800 84px "Bricolage Grotesque", "Outfit", sans-serif';
          ctx.fillText('Reader', 82, 274);
          ctx.fillText('Pass', 82, 358);

          ctx.fillStyle = '#F43F8A';
          ctx.beginPath();
          ctx.roundRect(306, 294, 90, 74, 18);
          ctx.fill();
          ctx.fillStyle = '#FAFAFA';
          ctx.font = '800 32px "JetBrains Mono", monospace';
          ctx.textAlign = 'center';
          ctx.fillText('26', 351, 342);

          // Torn electric-blue frame + photo inside
          const px = 86;
          const py = 424;
          const pw = w - 172;
          const ph = 520;
          ctx.save();
          ctx.beginPath();
          ctx.moveTo(px + 12, py + 8);
          for (let x = px + 40; x < px + pw; x += 48) {
            ctx.lineTo(x, py + ((x / 48) % 2 ? 16 : 0));
          }
          ctx.lineTo(px + pw, py + ph - 12);
          for (let x = px + pw - 36; x > px; x -= 48) {
            ctx.lineTo(x, py + ph - ((x / 48) % 2 ? 18 : 2));
          }
          ctx.closePath();
          ctx.fillStyle = '#1D7BE0';
          ctx.fill();
          ctx.clip();
          drawPortraitSubject(ctx, px, py, pw, ph, { shirt: '#111113', book: '#FAD337' });
          ctx.restore();

          // Pink decorative swoosh over lower corner
          ctx.strokeStyle = '#F472B6';
          ctx.lineWidth = 14;
          ctx.beginPath();
          ctx.moveTo(w - 280, 920);
          ctx.bezierCurveTo(w - 110, 810, w - 330, 750, w - 110, 740);
          ctx.stroke();

          // Soft stat pills row
          ctx.fillStyle = 'rgba(255, 255, 255, 0.72)';
          ctx.beginPath(); ctx.roundRect(86, 984, 210, 68, 16); ctx.fill();
          ctx.beginPath(); ctx.roundRect(318, 984, 210, 68, 16); ctx.fill();
          ctx.beginPath(); ctx.roundRect(560, 984, 378, 68, 16); ctx.fill();

          ctx.fillStyle = '#18181B';
          ctx.textAlign = 'center';
          ctx.font = '700 28px "Outfit", sans-serif';
          ctx.fillText(totalBooks + ' Buku', 191, 1028);
          ctx.fillText(totalStock + ' Stok', 423, 1028);
          ctx.font = '600 24px "JetBrains Mono", monospace';
          ctx.fillText(memberIdFor(user), 749, 1027);

          // Member name + role footer
          ctx.textAlign = 'left';
          ctx.fillStyle = '#18181B';
          ctx.font = '800 54px "Bricolage Grotesque", "Outfit", sans-serif';
          ctx.fillText(fullName.slice(0, 18), 86, 1146);
          ctx.fillStyle = '#4B5563';
          ctx.font = '600 30px "Outfit", sans-serif';
          ctx.fillText(uname + '  ·  ' + role, 86, 1204);
        } else if (state.theme === 'retro') {
          // Reference #5: Radial cobalt/cream sunburst, double green/gold border, arched center frame, retro banner
          drawSunburstRays(ctx, w / 2, h / 2, h, 24, '#FAF0DC', '#264FA3');

          // Double green & gold retro border
          ctx.strokeStyle = '#1C6B48';
          ctx.lineWidth = 24;
          ctx.strokeRect(20, 20, w - 40, h - 40);
          ctx.strokeStyle = '#FAD337';
          ctx.lineWidth = 6;
          ctx.strokeRect(36, 36, w - 72, h - 72);

          // Header ribbon box
          ctx.fillStyle = '#FAD337';
          ctx.beginPath();
          ctx.roundRect(w / 2 - 220, 146, 440, 74, 20);
          ctx.fill();
          ctx.lineWidth = 5;
          ctx.strokeStyle = '#1C6B48';
          ctx.stroke();

          ctx.fillStyle = '#1C6B48';
          ctx.textAlign = 'center';
          ctx.font = '800 28px "Bricolage Grotesque", "Outfit", sans-serif';
          ctx.fillText(affiliation.toUpperCase().slice(0, 21), w / 2, 193);

          // Bold retro display label
          ctx.lineWidth = 10;
          ctx.strokeStyle = '#111113';
          ctx.font = '800 66px "Bricolage Grotesque", "Outfit", sans-serif';
          ctx.strokeText(role.slice(0, 14), w / 2, 306);
          ctx.fillStyle = '#F15A24';
          ctx.fillText(role.slice(0, 14), w / 2, 306);

          // Arched portrait frame
          const ax = w / 2 - 200;
          const ay = 366;
          const aw = 400;
          const ah = 540;
          ctx.save();
          ctx.beginPath();
          ctx.moveTo(ax, ay + ah);
          ctx.lineTo(ax, ay + aw / 2);
          ctx.arc(w / 2, ay + aw / 2, aw / 2, Math.PI, 0);
          ctx.lineTo(ax + aw, ay + ah);
          ctx.closePath();
          ctx.fillStyle = '#FAF0DC';
          ctx.fill();
          ctx.lineWidth = 14;
          ctx.strokeStyle = '#1C6B48';
          ctx.stroke();
          ctx.clip();
          drawPortraitSubject(ctx, ax, ay, aw, ah, { shirt: '#F15A24', book: '#FAD337' });
          ctx.restore();

          // Gold starburst doodle left
          ctx.fillStyle = '#FAD337';
          ctx.beginPath();
          ctx.arc(138, 600, 36, 0, Math.PI * 2);
          ctx.fill();
          ctx.strokeStyle = '#111113';
          ctx.lineWidth = 5;
          ctx.stroke();

          // Bottom retro nameplate ribbon
          ctx.fillStyle = '#FAD337';
          ctx.beginPath();
          ctx.roundRect(110, 1020, w - 220, 150, 24);
          ctx.fill();
          ctx.strokeStyle = '#1C6B48';
          ctx.lineWidth = 7;
          ctx.stroke();

          ctx.fillStyle = '#111113';
          ctx.textAlign = 'center';
          ctx.font = '800 48px "Bricolage Grotesque", "Outfit", sans-serif';
          ctx.fillText(fullName.slice(0, 16), w / 2, 1094);
          ctx.fillStyle = '#1C6B48';
          ctx.font = '700 28px "JetBrains Mono", monospace';
          ctx.fillText(memberIdFor(user) + '  ·  ' + uname, w / 2, 1142);
        } else {
          // Reference #1 (Default Editorial): Warm cream card, bold stacked headline + lime dot, tool rail + lime photo box + barcode
          ctx.fillStyle = '#F4F1EA';
          ctx.fillRect(0, 0, w, h);

          ctx.textAlign = 'left';
          ctx.fillStyle = '#18181B';
          ctx.font = '500 54px "Outfit", sans-serif';
          ctx.fillText('katalog buku', 92, 232);
          ctx.font = '800 92px "Bricolage Grotesque", "Outfit", sans-serif';
          ctx.fillText('gin books', 90, 326);
          ctx.font = '500 76px "Outfit", sans-serif';
          ctx.fillText('pass', 92, 404);

          // Lime-yellow accent dot
          ctx.fillStyle = '#C6F432';
          ctx.beginPath();
          ctx.arc(294, 396, 16, 0, Math.PI * 2);
          ctx.fill();

          // Left crisp badge stack + vertical divider line
          const railX = 118;
          const badges = [
            ['#18181B', '#FAFAFA', 'Gb'],
            ['#C6F432', '#111113', 'Go'],
            ['#FAFAFA', '#18181B', 'DB'],
            ['#FAFAFA', '#18181B', 'UI']
          ];
          badges.forEach(([bg, fg, txt], idx) => {
            const by = 486 + idx * 108;
            ctx.fillStyle = bg;
            ctx.beginPath();
            ctx.roundRect(railX, by, 72, 72, 14);
            ctx.fill();
            ctx.strokeStyle = '#18181B';
            ctx.lineWidth = 3;
            ctx.stroke();
            ctx.fillStyle = fg;
            ctx.textAlign = 'center';
            ctx.font = '800 28px "JetBrains Mono", monospace';
            ctx.fillText(txt, railX + 36, by + 46);
          });

          ctx.strokeStyle = 'rgba(24, 24, 27, 0.35)';
          ctx.lineWidth = 3;
          ctx.beginPath();
          ctx.moveTo(234, 480);
          ctx.lineTo(234, 920);
          ctx.stroke();

          // Vibrant lime photo block right of divider
          const px = 286;
          const py = 468;
          const pSize = 590;
          ctx.save();
          ctx.beginPath();
          ctx.roundRect(px, py, pSize, 468, 34);
          ctx.clip();
          ctx.fillStyle = '#C6F432';
          ctx.fillRect(px, py, pSize, 468);
          drawPortraitSubject(ctx, px, py, pSize, 468, { shirt: '#18181B', book: '#FAFAFA' });
          ctx.restore();

          // Name with lime highlighter underline
          ctx.fillStyle = '#C6F432';
          ctx.fillRect(286, 1020, Math.min(620, Math.max(280, fullName.length * 36)), 20);

          ctx.textAlign = 'left';
          ctx.fillStyle = '#111113';
          ctx.font = '800 58px "Bricolage Grotesque", "Outfit", sans-serif';
          ctx.fillText(fullName.slice(0, 17), 286, 1030);
          ctx.fillStyle = '#52525B';
          ctx.font = '500 32px "Outfit", sans-serif';
          ctx.fillText(role + '  ·  ' + uname, 286, 1086);

          // Crisp bottom barcode + quote
          const barX = 96;
          const barY = 1212;
          ctx.fillStyle = '#18181B';
          for (let b = 0; b < 34; b++) {
            const bw = (hashCode(uname + b) % 3 === 0) ? 10 : 5;
            if (b % 5 !== 4) ctx.fillRect(barX + b * 12, barY, bw, 94);
          }

          ctx.strokeStyle = 'rgba(24, 24, 27, 0.35)';
          ctx.beginPath();
          ctx.moveTo(548, 1212);
          ctx.lineTo(548, 1306);
          ctx.stroke();

          ctx.fillStyle = '#27272A';
          ctx.font = '500 24px "Outfit", sans-serif';
          ctx.fillText(mottoLines[0], 580, 1252);
          ctx.fillText(mottoLines[1] || affiliation.slice(0, 20), 580, 1288);
        }

        const snapCtx = latestFrontCanvas.getContext('2d');
        if (snapCtx) snapCtx.drawImage(canvas, 0, 0);
      };

      const paintBackFace = (canvas, user, stats) => {
        const w = canvas.width;
        const h = canvas.height;
        const ctx = canvas.getContext('2d');
        if (!ctx) return;
        const th = LANYARD_THEMES[state.theme] || LANYARD_THEMES.editorial;

        if (state.theme === 'retro') {
          drawSunburstRays(ctx, w / 2, h / 2, h, 24, '#FAF0DC', '#264FA3');
          ctx.strokeStyle = '#1C6B48';
          ctx.lineWidth = 24;
          ctx.strokeRect(20, 20, w - 40, h - 40);
          ctx.strokeStyle = '#FAD337';
          ctx.lineWidth = 6;
          ctx.strokeRect(36, 36, w - 72, h - 72);
        } else {
          ctx.fillStyle = th.backBg;
          ctx.fillRect(0, 0, w, h);
          ctx.strokeStyle = th.qrRing;
          ctx.lineWidth = 4;
          ctx.globalAlpha = 0.28;
          ctx.strokeRect(32, 32, w - 64, h - 64);
          ctx.globalAlpha = 1;
        }

        // Brand header
        const id = getEffectiveIdentity(user);
        drawApertureG(ctx, w / 2 - 188, 170, 56, state.theme === 'creator' || state.theme === 'retro' ? '#111113' : '#FAFAFA', '#FAD337');
        ctx.fillStyle = th.backValid;
        ctx.textAlign = 'left';
        ctx.font = '800 30px "Bricolage Grotesque", "Outfit", sans-serif';
        ctx.fillText('GIN BOOKS', w / 2 - 116, 202);
        ctx.fillStyle = th.backAccent;
        ctx.font = '600 18px "JetBrains Mono", monospace';
        ctx.fillText(id.affiliation.toUpperCase().slice(0, 26), w / 2 - 116, 228);

        // Crisp framed deterministic QR matrix
        const qrSize = 368;
        const qx = w / 2 - qrSize / 2;
        const qy = 300;
        ctx.fillStyle = '#FAFAFA';
        ctx.beginPath();
        ctx.roundRect(qx - 20, qy - 20, qrSize + 40, qrSize + 40, 24);
        ctx.fill();
        ctx.strokeStyle = th.qrRing;
        ctx.lineWidth = 5;
        ctx.stroke();

        const cells = 19;
        const cellPx = qrSize / cells;
        const seed = hashCode(((user && user.username) || 'gin-books') + '|2026|' + state.theme);
        let s = seed || 1;
        const nextBit = () => {
          s = (Math.imul(1664525, s) + 1013904223) >>> 0;
          return (s >>> 30) & 1;
        };
        const isFinder = (r, c) =>
          (r < 7 && c < 7) || (r < 7 && c >= cells - 7) || (r >= cells - 7 && c < 7);

        ctx.fillStyle = '#111113';
        for (let r = 0; r < cells; r++) {
          for (let c = 0; c < cells; c++) {
            if (isFinder(r, c)) {
              const lr = r >= cells - 7 ? r - (cells - 7) : r;
              const lc = c >= cells - 7 ? c - (cells - 7) : c;
              const on = lr === 0 || lr === 6 || lc === 0 || lc === 6 || (lr >= 2 && lr <= 4 && lc >= 2 && lc <= 4);
              if (on) ctx.fillRect(qx + c * cellPx + 1, qy + r * cellPx + 1, cellPx - 2, cellPx - 2);
            } else if (nextBit()) {
              ctx.fillRect(qx + c * cellPx + 1, qy + r * cellPx + 1, cellPx - 2, cellPx - 2);
            }
          }
        }

        // Card summary slab on back
        if (state.theme === 'retro') {
          ctx.fillStyle = '#FAF0DC';
          ctx.beginPath();
          ctx.roundRect(110, 720, w - 220, 270, 22);
          ctx.fill();
          ctx.strokeStyle = '#1C6B48';
          ctx.lineWidth = 5;
          ctx.stroke();
        }

        ctx.textAlign = 'center';
        ctx.fillStyle = th.backAccent;
        ctx.font = '800 44px "JetBrains Mono", monospace';
        ctx.fillText(memberIdFor(user), w / 2, 782);

        ctx.fillStyle = th.backText;
        ctx.font = '600 25px "Outfit", sans-serif';
        const totalBooks = (stats && stats.total_books) ?? 0;
        const totalStock = (stats && stats.total_stock) ?? 0;
        const saved = (stats && stats.bookmarked_count) ?? 0;
        ctx.fillText(`Koleksi: ${totalBooks} Judul  ·  Stok: ${totalStock} pcs`, w / 2, 846);
        ctx.fillText(`Tersimpan: ${saved} Favorit  ·  Status: Aktif`, w / 2, 888);

        ctx.fillStyle = th.backValid;
        ctx.font = '700 22px "JetBrains Mono", monospace';
        ctx.fillText('BERLAKU  2026 – 2027', w / 2, 956);

        // Bottom pass reader emblem
        ctx.fillStyle = '#F15A24';
        ctx.beginPath();
        ctx.roundRect(w / 2 - 142, 1146, 284, 134, 24);
        ctx.fill();
        ctx.lineWidth = 6;
        ctx.strokeStyle = '#111113';
        ctx.stroke();

        ctx.fillStyle = '#FAFAFA';
        ctx.beginPath();
        ctx.roundRect(w / 2 - 86, 1068, 172, 126, 16);
        ctx.fill();
        ctx.stroke();

        ctx.fillStyle = '#2DD4BF';
        ctx.fillRect(w / 2 - 62, 1094, 124, 24);
        ctx.fillStyle = '#111113';
        ctx.fillRect(w / 2 - 62, 1134, 86, 12);
        ctx.fillRect(w / 2 - 62, 1158, 124, 10);
      };

      const paintStrapTexture = (canvas) => {
        const across = 192;
        const along = 384;
        canvas.width = across;
        canvas.height = along;
        const ctx = canvas.getContext('2d');
        if (!ctx) return 2;
        ctx.fillStyle = '#111113';
        ctx.fillRect(0, 0, across, along);
        ctx.fillStyle = 'rgba(250, 211, 55, 0.45)';
        for (let y = 0; y < along; y += 14) {
          ctx.fillRect(14, y, 4, 8);
          ctx.fillRect(across - 18, y, 4, 8);
        }
        ctx.save();
        ctx.translate(across / 2, along / 2);
        ctx.rotate(-Math.PI / 2);
        ctx.fillStyle = '#FAFAFA';
        ctx.font = '800 24px "Bricolage Grotesque", sans-serif';
        ctx.textAlign = 'center';
        ctx.textBaseline = 'middle';
        ctx.fillText('GIN BOOKS  ·  PASS', 0, 0);
        ctx.restore();
        return along / across;
      };

      function mountFallbackLanyard(stage, initial) {
        stage.querySelectorAll('.lanyard-canvas, .lanyard-fallback').forEach(el => el.remove());
        const wrap = document.createElement('div');
        wrap.className = 'lanyard-fallback';
        wrap.innerHTML = `
          <div class="lanyard-fallback-rig" id="fallbackRig">
            <div class="lanyard-fallback-strap">GIN BOOKS</div>
            <div class="lanyard-fallback-clip" id="fallbackClip"></div>
            <div class="lanyard-fallback-card" id="fallbackCard">
              <div class="lanyard-fallback-face"><canvas width="${FACE_WIDTH}" height="${FACE_HEIGHT}" id="fbFront"></canvas></div>
              <div class="lanyard-fallback-face lanyard-fallback-face--back"><canvas width="${FACE_WIDTH}" height="${FACE_HEIGHT}" id="fbBack"></canvas></div>
            </div>
          </div>
        `;
        stage.appendChild(wrap);

        const rig = wrap.querySelector('#fallbackRig');
        const clip = wrap.querySelector('#fallbackClip');
        const card = wrap.querySelector('#fallbackCard');
        const fCanvas = wrap.querySelector('#fbFront');
        const bCanvas = wrap.querySelector('#fbBack');

        let angle = 0;
        let vel = 0;
        let flipped = false;
        let dragging = false;
        let startX = 0;
        let moved = false;
        let rafId = 0;
        const reduced = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;

        const applyVisuals = () => {
          const metal = METALS[state.metal] || METALS.silver;
          clip.style.background = metal.color;
          paintFrontFace(fCanvas, state.user);
          paintBackFace(bCanvas, state.user, state.stats);
        };

        const step = () => {
          rafId = 0;
          if (!wrap.isConnected) return;
          if (!dragging && !reduced) {
            const force = -0.09 * angle;
            vel = (vel + force) * 0.90;
            angle += vel;
          }
          rig.style.transform = `rotate(${angle.toFixed(2)}deg)`;
          if (!reduced && (dragging || Math.abs(angle) > 0.05 || Math.abs(vel) > 0.05)) {
            rafId = requestAnimationFrame(step);
          }
        };

        wrap.addEventListener('pointerdown', (e) => {
          dragging = true;
          moved = false;
          startX = e.clientX;
          wrap.setPointerCapture?.(e.pointerId);
          if (!rafId) rafId = requestAnimationFrame(step);
        });
        wrap.addEventListener('pointermove', (e) => {
          if (!dragging) return;
          const dx = e.clientX - startX;
          if (Math.abs(dx) > 6) moved = true;
          angle = Math.max(-28, Math.min(28, dx * 0.14));
          vel = 0;
        });
        wrap.addEventListener('pointerup', (e) => {
          if (!dragging) return;
          dragging = false;
          wrap.releasePointerCapture?.(e.pointerId);
          if (!moved) {
            flipped = !flipped;
            card.classList.toggle('is-flipped', flipped);
          }
          if (!rafId && !reduced) rafId = requestAnimationFrame(step);
        });
        wrap.addEventListener('pointercancel', () => { dragging = false; });

        applyVisuals();
        if (!reduced) {
          angle = 8;
          rafId = requestAnimationFrame(step);
        }

        return {
          update() { applyVisuals(); },
          resize() {},
          nudgeRight() {
            if (reduced) return;
            angle = 15;
            vel = 2.8;
            if (!rafId) rafId = requestAnimationFrame(step);
          },
          hopEntrance() {
            if (reduced) return;
            flipped = false;
            card.classList.remove('is-flipped');
            angle = 18;
            vel = 3.2;
            if (!rafId) rafId = requestAnimationFrame(step);
          },
          flip() { flipped = !flipped; card.classList.toggle('is-flipped', flipped); },
          dispose() { cancelAnimationFrame(rafId); wrap.remove(); }
        };
      }

      async function createThreeLanyard(stage) {
        const THREE = await (threeLibPromise ||= import('/static/vendor/three.module.min.js'));
        if (!stage.isConnected) return null;

        let renderer;
        try {
          renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true, powerPreference: 'high-performance' });
        } catch {
          return null;
        }
        renderer.setClearColor(0x000000, 0);
        renderer.outputColorSpace = THREE.SRGBColorSpace;
        renderer.toneMapping = THREE.NeutralToneMapping;
        renderer.toneMappingExposure = 1;

        const canvas = renderer.domElement;
        canvas.className = 'lanyard-canvas';
        canvas.setAttribute('aria-hidden', 'true');
        stage.querySelectorAll('.lanyard-canvas, .lanyard-fallback').forEach(el => el.remove());
        stage.appendChild(canvas);

        const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));
        const mix = (a, b, t) => a + (b - a) * t;
        const traceRoundedRect = (path, x, y, w, h, r) => {
          const rad = Math.max(0, Math.min(r, w / 2, h / 2));
          const k = rad * 0.4477;
          path.moveTo(x + rad, y);
          path.lineTo(x + w - rad, y);
          path.bezierCurveTo(x + w - k, y, x + w, y + k, x + w, y + rad);
          path.lineTo(x + w, y + h - rad);
          path.bezierCurveTo(x + w, y + h - k, x + w - k, y + h, x + w - rad, y + h);
          path.lineTo(x + rad, y + h);
          path.bezierCurveTo(x + k, y + h, x, y + h - k, x, y + h - rad);
          path.lineTo(x, y + rad);
          path.bezierCurveTo(x, y + k, x + k, y, x + rad, y);
        };

        const ringY = CARD_H / 2 - 0.055;
        const hangY = ringY + RING_RADIUS;
        const slot = { width: 0.34, height: 0.07, y: CARD_H / 2 - 0.13 };

        const outline = new THREE.Shape();
        traceRoundedRect(outline, -CARD_W / 2 + BEVEL, -CARD_H / 2 + BEVEL, CARD_W - BEVEL * 2, CARD_H - BEVEL * 2, CARD_RADIUS - BEVEL);
        const hole = new THREE.Path();
        traceRoundedRect(hole, -slot.width / 2 - BEVEL, slot.y - slot.height / 2 - BEVEL, slot.width + BEVEL * 2, slot.height + BEVEL * 2, slot.height / 2 + BEVEL);
        outline.holes.push(hole);

        const bodyGeom = new THREE.ExtrudeGeometry(outline, { depth: THICKNESS, bevelEnabled: true, bevelThickness: BEVEL, bevelSize: BEVEL, bevelSegments: 5, curveSegments: 24 });
        bodyGeom.translate(0, 0, -THICKNESS / 2);
        const faceGeom = new THREE.ShapeGeometry(outline, 24);
        const fPos = faceGeom.getAttribute('position');
        const fUv = faceGeom.getAttribute('uv');
        for (let i = 0; i < fPos.count; i++) fUv.setXY(i, (fPos.getX(i) + CARD_W / 2) / CARD_W, (fPos.getY(i) + CARD_H / 2) / CARD_H);
        fUv.needsUpdate = true;

        const clampShape = new THREE.Shape();
        const cw = STRAP_WIDTH * 1.16;
        traceRoundedRect(clampShape, -cw / 2 + 0.014, -CLAMP_BODY / 2 + 0.014, cw - 0.028, CLAMP_BODY - 0.028, 0.024);
        const clampGeom = new THREE.ExtrudeGeometry(clampShape, { depth: 0.02, bevelEnabled: true, bevelThickness: 0.014, bevelSize: 0.014, bevelSegments: 6, curveSegments: 10 });
        clampGeom.translate(0, 0, -0.01);

        const bandGeom = new THREE.BufferGeometry();
        const cols = BAND_COLUMNS.length;
        bandGeom.setAttribute('position', new THREE.BufferAttribute(new Float32Array(SAMPLES * cols * 3), 3));
        bandGeom.setAttribute('normal', new THREE.BufferAttribute(new Float32Array(SAMPLES * cols * 3), 3));
        bandGeom.setAttribute('uv', new THREE.BufferAttribute(new Float32Array(SAMPLES * cols * 2), 2));
        const indices = [];
        for (let i = 0; i < SAMPLES - 1; i++) {
          for (let c = 0; c < cols - 1; c++) {
            const a = i * cols + c;
            indices.push(a, a + cols, a + 1, a + 1, a + cols, a + cols + 1);
          }
        }
        bandGeom.setIndex(indices);

        // Studio environment panels
        const envScene = new THREE.Scene();
        envScene.background = new THREE.Color(0.035, 0.035, 0.04);
        const envPlane = new THREE.PlaneGeometry(1, 1);
        const envMats = [];
        [
          [2.6, [0, 4.5, 8], [9, 4], 0],
          [5.5, [-5.5, 0.5, 7], [0.9, 14], 0],
          [4.0, [5, -0.5, 8], [0.6, 14], 0],
          [3.2, [0, -1, 9], [24, 0.35], Math.PI / 3],
          [1.4, [0, 6, -6], [12, 4], 0]
        ].forEach(([int, pos, sc, rot]) => {
          const mat = new THREE.MeshBasicMaterial({ color: new THREE.Color(int, int, int), side: THREE.DoubleSide });
          envMats.push(mat);
          const m = new THREE.Mesh(envPlane, mat);
          m.position.set(...pos);
          m.scale.set(sc[0], sc[1], 1);
          m.lookAt(0, 0, 0);
          m.rotateZ(rot);
          envScene.add(m);
        });
        const pmrem = new THREE.PMREMGenerator(renderer);
        const environment = pmrem.fromScene(envScene, 0.035);
        pmrem.dispose();
        envPlane.dispose();
        envMats.forEach(m => m.dispose());

        const anisotropy = Math.min(8, renderer.capabilities.getMaxAnisotropy());
        const scene = new THREE.Scene();
        scene.environment = environment.texture;
        const camera = new THREE.PerspectiveCamera(FOV, 1, 0.1, 200);
        const keyLight = new THREE.DirectionalLight(0xffffff, 1.55);
        keyLight.position.set(-2.5, 4, 6);
        const fillLight = new THREE.DirectionalLight(0xffffff, 0.38);
        fillLight.position.set(3, -1, 4);
        const alcoveSpot = new THREE.SpotLight(0xffe7a3, 5.2, 12, Math.PI / 2.4, 0.88, 1.15);
        alcoveSpot.position.set(0, 2.05, -0.85);
        alcoveSpot.target.position.set(0, -0.4, -2.2);
        const alcoveWarm = new THREE.PointLight(0xd99b4e, 1.35, 7, 1.4);
        alcoveWarm.position.set(0, -0.35, -1.35);
        scene.add(keyLight, fillLight, alcoveSpot, alcoveSpot.target, alcoveWarm);

        // Procedural smoked walnut/obsidian grain & book spine textures for recessed 3D bookcase
        const makeGrainTex = (w, h, base, streak, bands) => {
          const c = document.createElement('canvas');
          c.width = w; c.height = h;
          const x = c.getContext('2d');
          if (x) {
            x.fillStyle = base;
            x.fillRect(0, 0, w, h);
            for (let i = 0; i < 64; i++) {
              x.fillStyle = streak;
              x.fillRect((i * 23) % w, 0, 2 + (i % 4), h);
            }
            if (bands) {
              x.fillStyle = 'rgba(250, 211, 55, 0.36)';
              x.fillRect(0, Math.round(h * 0.14), w, 4);
              x.fillRect(0, Math.round(h * 0.80), w, 3);
              x.fillStyle = 'rgba(255, 255, 255, 0.12)';
              x.fillRect(0, Math.round(h * 0.18), w, 2);
            }
          }
          const t = new THREE.CanvasTexture(c);
          t.colorSpace = THREE.SRGBColorSpace;
          t.anisotropy = anisotropy;
          return t;
        };
        const wallTex = makeGrainTex(128, 128, '#131319', 'rgba(255,255,255,0.018)', false);
        const bookTex = makeGrainTex(128, 128, '#E4E2DC', 'rgba(0,0,0,0.07)', true);
        const wallMat = new THREE.MeshStandardMaterial({ map: wallTex, roughness: 0.9, metalness: 0.06, side: THREE.DoubleSide });
        const shelfMat = new THREE.MeshStandardMaterial({ map: wallTex, color: '#211D25', roughness: 0.72, metalness: 0.1 });
        const shelfTrimMat = new THREE.MeshStandardMaterial({ color: '#38303E', roughness: 0.5, metalness: 0.25 });
        const ledMat = new THREE.MeshBasicMaterial({ color: 0xffdf82 });
        const bookMat = new THREE.MeshStandardMaterial({ map: bookTex, roughness: 0.78, metalness: 0.1 });
        const bookUnitGeom = new THREE.BoxGeometry(1, 1, 1);
        const alcoveGroup = new THREE.Group();
        scene.add(alcoveGroup);

        let lastAlcoveKey = '';
        const rebuildAlcove = (viewW, viewH, camZ) => {
          const key = viewW.toFixed(2) + '|' + viewH.toFixed(2);
          if (key === lastAlcoveKey) return;
          lastAlcoveKey = key;
          alcoveGroup.children.slice().forEach((ch) => {
            if (ch.geometry && ch.geometry !== bookUnitGeom) ch.geometry.dispose();
            alcoveGroup.remove(ch);
          });

          const zFront = 0.25;
          const zBack = -2.38;
          const sFront = (camZ - zFront) / camZ;
          const sBack = (camZ - zBack) / camZ;
          const fw = (viewW / 2) * sFront * 1.04;
          const fh = (viewH / 2) * sFront * 1.04;
          const bw = (viewW / 2) * sBack * 0.78;
          const bh = (viewH / 2) * sBack * 0.80;

          const makeQuad = (a, b, c, d, mat) => {
            const g = new THREE.BufferGeometry();
            g.setAttribute('position', new THREE.Float32BufferAttribute([...a, ...b, ...c, ...d], 3));
            g.setAttribute('uv', new THREE.Float32BufferAttribute([0, 0, 1, 0, 1, 1, 0, 1], 2));
            g.setIndex([0, 1, 2, 0, 2, 3]);
            g.computeVertexNormals();
            return new THREE.Mesh(g, mat);
          };

          // Tapered 1-point perspective recessed chamber
          alcoveGroup.add(
            makeQuad([-bw, -bh, zBack], [bw, -bh, zBack], [bw, bh, zBack], [-bw, bh, zBack], wallMat),
            makeQuad([-fw, -fh, zFront], [-bw, -bh, zBack], [-bw, bh, zBack], [-fw, fh, zFront], wallMat),
            makeQuad([bw, -bh, zBack], [fw, -fh, zFront], [fw, fh, zFront], [bw, bh, zBack], wallMat),
            makeQuad([-bw, bh, zBack], [bw, bh, zBack], [fw, fh, zFront], [-fw, fh, zFront], wallMat),
            makeQuad([-fw, -fh, zFront], [fw, -fh, zFront], [bw, -bh, zBack], [-bw, -bh, zBack], wallMat)
          );

          // Recessed inner bookcase pilasters & warm top light strip
          const shelfDepth = 0.74;
          const shelfZ = zBack + shelfDepth / 2;
          const stileW = 0.08;
          [-bw * 0.94, bw * 0.94].forEach((sx) => {
            const stile = new THREE.Mesh(new THREE.BoxGeometry(stileW, bh * 1.92, shelfDepth + 0.04), shelfMat);
            stile.position.set(sx, 0, shelfZ);
            alcoveGroup.add(stile);
          });
          const cornice = new THREE.Mesh(new THREE.BoxGeometry(bw * 1.94, 0.07, shelfDepth + 0.06), shelfMat);
          cornice.position.set(0, bh * 0.89, shelfZ);
          alcoveGroup.add(cornice);
          const led = new THREE.Mesh(new THREE.BoxGeometry(bw * 1.72, 0.016, 0.024), ledMat);
          led.position.set(0, bh * 0.85, zBack + shelfDepth - 0.06);
          alcoveGroup.add(led);

          // 3 horizontal bookshelves + seeded minimal hardcover collection (single InstancedMesh draw call)
          const shelfYs = [bh * 0.30, -bh * 0.16, -bh * 0.62];
          const shelfW = bw * 1.88;
          const bookPalette = ['#25252E', '#3A2C22', '#643224', '#725A26', '#21423C', '#263448', '#5B5449', '#302826'];
          const items = [];
          let seed = 202605;
          const rand = () => {
            seed = (Math.imul(1664525, seed) + 1013904223) >>> 0;
            return seed / 4294967296;
          };

          shelfYs.forEach((sy, sIdx) => {
            const plank = new THREE.Mesh(new THREE.BoxGeometry(shelfW, 0.056, shelfDepth), shelfMat);
            plank.position.set(0, sy, shelfZ);
            alcoveGroup.add(plank);
            const lip = new THREE.Mesh(new THREE.BoxGeometry(shelfW, 0.02, 0.02), shelfTrimMat);
            lip.position.set(0, sy + 0.018, zBack + shelfDepth + 0.008);
            alcoveGroup.add(lip);

            const topY = sy + 0.028;
            let cursorX = -bw * 0.84 + (sIdx % 2) * 0.06;
            const maxX = bw * 0.84;
            while (cursorX < maxX - 0.14) {
              const gapRoll = rand();
              if (gapRoll < 0.14) {
                // Horizontal stack of 2 books for rhythm variety
                const sw = 0.28 + rand() * 0.08;
                const sh = 0.055 + rand() * 0.018;
                const sd = 0.36 + rand() * 0.06;
                if (cursorX + sw < maxX) {
                  items.push({ x: cursorX + sw / 2, y: topY + sh / 2, z: shelfZ + 0.03, w: sw, h: sh, d: sd, rz: 0, col: bookPalette[Math.floor(rand() * bookPalette.length)] });
                  items.push({ x: cursorX + sw / 2, y: topY + sh * 1.48, z: shelfZ + 0.04, w: sw * 0.9, h: sh * 0.9, d: sd * 0.92, rz: 0, col: bookPalette[Math.floor(rand() * bookPalette.length)] });
                }
                cursorX += sw + 0.14 + rand() * 0.18;
                continue;
              }
              const w = 0.075 + rand() * 0.068;
              const h = 0.34 + rand() * 0.24;
              const d = 0.44 + rand() * 0.10;
              const lean = gapRoll > 0.88 ? (rand() > 0.5 ? 0.13 : -0.13) : 0;
              const extraX = Math.abs(Math.sin(lean)) * (h * 0.45);
              if (cursorX + w + extraX > maxX) break;
              items.push({
                x: cursorX + w / 2 + extraX * 0.5,
                y: topY + (h * Math.cos(lean)) / 2,
                z: shelfZ + (rand() - 0.4) * 0.08,
                w, h, d, rz: lean,
                col: bookPalette[Math.floor(rand() * bookPalette.length)]
              });
              cursorX += w + extraX + (gapRoll > 0.88 ? 0.08 : 0.008);
            }
          });

          if (items.length) {
            const inst = new THREE.InstancedMesh(bookUnitGeom, bookMat, items.length);
            const dummy = new THREE.Object3D();
            const cObj = new THREE.Color();
            items.forEach((it, idx) => {
              dummy.position.set(it.x, it.y, it.z);
              dummy.rotation.set(0, 0, it.rz);
              dummy.scale.set(it.w, it.h, it.d);
              dummy.updateMatrix();
              inst.setMatrixAt(idx, dummy.matrix);
              cObj.set(it.col);
              inst.setColorAt(idx, cObj);
            });
            inst.instanceMatrix.needsUpdate = true;
            if (inst.instanceColor) inst.instanceColor.needsUpdate = true;
            alcoveGroup.add(inst);
          }
        };

        const frontCanvas = document.createElement('canvas');
        frontCanvas.width = FACE_WIDTH;
        frontCanvas.height = FACE_HEIGHT;
        const backCanvas = document.createElement('canvas');
        backCanvas.width = FACE_WIDTH;
        backCanvas.height = FACE_HEIGHT;
        const strapCanvas = document.createElement('canvas');
        const tileRatio = paintStrapTexture(strapCanvas);

        const frontTexture = new THREE.CanvasTexture(frontCanvas);
        frontTexture.colorSpace = THREE.SRGBColorSpace;
        frontTexture.anisotropy = anisotropy;
        const backTexture = new THREE.CanvasTexture(backCanvas);
        backTexture.colorSpace = THREE.SRGBColorSpace;
        backTexture.anisotropy = anisotropy;
        const strapTexture = new THREE.CanvasTexture(strapCanvas);
        strapTexture.colorSpace = THREE.SRGBColorSpace;
        strapTexture.anisotropy = anisotropy;
        strapTexture.wrapS = THREE.ClampToEdgeWrapping;
        strapTexture.wrapT = THREE.RepeatWrapping;

        const foilUniforms = {
          foilStrength: { value: 0 },
          foilAspect: { value: CARD_H / CARD_W },
          foilKey: { value: new THREE.Vector3() },
          foilFill: { value: new THREE.Vector3() },
          foilTop: { value: new THREE.Vector3() }
        };
        const injectFoil = (shader) => {
          Object.assign(shader.uniforms, foilUniforms);
          shader.vertexShader = shader.vertexShader.replace('#include <common>', `#include <common>\n${FOIL_VERTEX_HEAD}`).replace('#include <project_vertex>', `#include <project_vertex>\n${FOIL_VERTEX_BODY}`);
          shader.fragmentShader = shader.fragmentShader.replace('#include <common>', `#include <common>\n${FOIL_FRAGMENT_HEAD}`).replace('#include <opaque_fragment>', `${FOIL_FRAGMENT_BODY}\n#include <opaque_fragment>`);
        };

        const frontMaterial = new THREE.MeshPhysicalMaterial({ map: frontTexture });
        const backMaterial = new THREE.MeshPhysicalMaterial({ map: backTexture });
        frontMaterial.onBeforeCompile = injectFoil;
        backMaterial.onBeforeCompile = injectFoil;
        const edgeMaterial = new THREE.MeshPhysicalMaterial({ color: '#E8E3D5', roughness: 0.35, clearcoat: 1, clearcoatRoughness: 0.08 });
        const metalMaterial = new THREE.MeshStandardMaterial({ metalness: 1 });
        const bandMaterial = new THREE.MeshPhysicalMaterial({
          map: strapTexture,
          roughness: 0.68,
          sheen: 1,
          sheenRoughness: 0.42,
          sheenColor: new THREE.Color(0.32, 0.32, 0.34),
          side: THREE.DoubleSide
        });

        const cardGroup = new THREE.Group();
        const bodyMesh = new THREE.Mesh(bodyGeom, edgeMaterial);
        const frontMesh = new THREE.Mesh(faceGeom, frontMaterial);
        const backMesh = new THREE.Mesh(faceGeom.clone(), backMaterial);
        frontMesh.position.z = THICKNESS / 2 + BEVEL + 0.0006;
        backMesh.rotation.y = Math.PI;
        backMesh.position.z = -(THICKNESS / 2 + BEVEL + 0.0006);
        const ring = new THREE.Mesh(new THREE.TorusGeometry(RING_RADIUS, RING_TUBE, 18, 72), metalMaterial);
        ring.rotation.y = Math.PI / 2 - 0.7;
        ring.position.set(0, ringY, 0);
        cardGroup.add(bodyMesh, frontMesh, backMesh, ring);
        scene.add(cardGroup);

        const band = new THREE.Mesh(bandGeom, bandMaterial);
        band.frustumCulled = false;
        scene.add(band);

        const clampGroup = new THREE.Group();
        const clampMesh = new THREE.Mesh(clampGeom, metalMaterial);
        clampMesh.position.y = EYELET_RADIUS + CLAMP_BODY / 2 - 0.004;
        const eyelet = new THREE.Mesh(new THREE.TorusGeometry(EYELET_RADIUS, 0.0105, 14, 40), metalMaterial);
        clampGroup.add(clampMesh, eyelet);
        scene.add(clampGroup);

        // Recessed studio floor contact shadow synced live to card swing
        const shadowCvs = document.createElement('canvas');
        shadowCvs.width = 128; shadowCvs.height = 128;
        const sCtx = shadowCvs.getContext('2d');
        if (sCtx) {
          const rg = sCtx.createRadialGradient(64, 64, 6, 64, 64, 62);
          rg.addColorStop(0, 'rgba(0, 0, 0, 0.65)');
          rg.addColorStop(0.55, 'rgba(0, 0, 0, 0.24)');
          rg.addColorStop(1, 'rgba(0, 0, 0, 0)');
          sCtx.fillStyle = rg;
          sCtx.fillRect(0, 0, 128, 128);
        }
        const shadowTex = new THREE.CanvasTexture(shadowCvs);
        const shadowGeom = new THREE.PlaneGeometry(3.2, 1.35);
        const shadowMat = new THREE.MeshBasicMaterial({ map: shadowTex, transparent: true, depthWrite: false, opacity: 0.6 });
        const floorShadow = new THREE.Mesh(shadowGeom, shadowMat);
        floorShadow.rotation.x = -Math.PI / 2;
        scene.add(floorShadow);

        const sim = {
          nodes: Array.from({ length: JOINTS + 1 }, () => new THREE.Vector3()),
          previous: Array.from({ length: JOINTS + 1 }, () => new THREE.Vector3()),
          velocities: Array.from({ length: JOINTS + 1 }, () => new THREE.Vector3()),
          lengths: new Float64Array(JOINTS),
          impulses: new Float64Array(JOINTS),
          rest: 1,
          anchor: new THREE.Vector3(),
          body: {
            position: new THREE.Vector3(),
            previous: new THREE.Vector3(),
            velocity: new THREE.Vector3(),
            quaternion: new THREE.Quaternion(),
            previousQuaternion: new THREE.Quaternion(),
            angular: new THREE.Vector3(),
            mass: 1,
            inverseInertia: new THREE.Vector3(
              12 / (CARD_H * CARD_H + 0.032 * 0.032),
              12 / (CARD_W * CARD_W + 0.032 * 0.032),
              12 / (CARD_W * CARD_W + CARD_H * CARD_H)
            ),
            hang: new THREE.Vector3(0, hangY, 0)
          },
          grab: null,
          turn: 0,
          twist: 0,
          twistRaw: 0,
          calm: 0
        };

        const sc = {
          a: new THREE.Vector3(), b: new THREE.Vector3(), c: new THREE.Vector3(),
          d: new THREE.Vector3(), e: new THREE.Vector3(), f: new THREE.Vector3(),
          g: new THREE.Vector3(), pin: new THREE.Vector3(), q: new THREE.Quaternion(), r: new THREE.Quaternion()
        };
        const applyInvInertia = (body, vec, out) => {
          sc.r.copy(body.quaternion).invert();
          out.copy(vec).applyQuaternion(sc.r);
          out.set(out.x * body.inverseInertia.x, out.y * body.inverseInertia.y, out.z * body.inverseInertia.z);
          return out.applyQuaternion(body.quaternion);
        };
        const rotateBody = (q, w) => {
          const { x: qx, y: qy, z: qz, w: qw } = q;
          q.x += 0.5 * (w.x * qw + w.y * qz - w.z * qy);
          q.y += 0.5 * (w.y * qw + w.z * qx - w.x * qz);
          q.z += 0.5 * (w.z * qw + w.x * qy - w.y * qx);
          q.w += 0.5 * (-w.x * qx - w.y * qy - w.z * qz);
          q.normalize();
        };
        const bodyWeight = (body, r, normal) => {
          const rn = sc.c.crossVectors(r, normal);
          return 1 / body.mass + rn.dot(applyInvInertia(body, rn, sc.d));
        };
        const pushBody = (body, r, impulse) => {
          body.position.addScaledVector(impulse, 1 / body.mass);
          rotateBody(body.quaternion, applyInvInertia(body, sc.e.crossVectors(r, impulse), sc.f));
        };
        const solveSegment = (i, h, phys) => {
          const { nodes, body } = sim;
          const a = nodes[i];
          const wa = i === 0 ? 0 : NODE_WEIGHT;
          const last = i === JOINTS - 1;
          const r = sc.g;
          let b = nodes[i + 1];
          if (last) {
            r.copy(body.hang).applyQuaternion(body.quaternion);
            b = sc.b.copy(body.position).add(r);
          }
          const delta = sc.a.subVectors(b, a);
          const len = delta.length();
          const stretch = len - sim.rest;
          if (stretch <= 0 || len < 1e-9) return;
          const normal = delta.divideScalar(len);
          const wb = last ? bodyWeight(body, r, normal) : NODE_WEIGHT;
          const rate = (len - sim.lengths[i]) / h;
          const tension = phys.hold * Math.tanh((phys.stiffness * stretch) / phys.hold) + phys.spring * stretch + phys.bandDamping * Math.max(0, rate);
          const room = tension * h * h - sim.impulses[i];
          if (room <= 0) return;
          const lambda = Math.min(stretch / (wa + wb), room);
          sim.impulses[i] += lambda;
          if (wa) a.addScaledVector(normal, lambda * wa);
          if (last) pushBody(body, r, normal.multiplyScalar(-lambda));
          else b.addScaledVector(normal, -lambda * wb);
        };
        const solvePin = (body, grab, target) => {
          const r = sc.g.copy(grab.local).applyQuaternion(body.quaternion);
          const delta = sc.a.copy(target).sub(body.position).sub(r);
          const d = delta.length();
          if (d < 1e-9) return;
          const normal = delta.divideScalar(d);
          pushBody(body, r, normal.multiplyScalar(d / bodyWeight(body, r, normal)));
        };

        const placeHanging = (intro) => {
          const { nodes, previous, velocities, body, anchor } = sim;
          nodes[0].copy(anchor);
          for (let i = 1; i <= JOINTS; i++) {
            nodes[i].copy(nodes[i - 1]);
            if (intro) nodes[i].x += sim.rest;
            else nodes[i].y -= sim.rest;
          }
          body.quaternion.identity();
          if (intro) body.quaternion.setFromAxisAngle(new THREE.Vector3(0, 0, 1), Math.PI / 2);
          const offset = sc.a.copy(body.hang).applyQuaternion(body.quaternion);
          body.position.copy(nodes[JOINTS]).sub(offset);
          body.previous.copy(body.position);
          body.previousQuaternion.copy(body.quaternion);
          body.velocity.set(0, 0, 0);
          body.angular.set(0, 0, 0);
          for (let i = 0; i <= JOINTS; i++) {
            previous[i].copy(nodes[i]);
            velocities[i].set(0, 0, 0);
          }
          sim.lengths.fill(sim.rest);
          sim.turn = 0; sim.twist = 0; sim.twistRaw = 0; sim.calm = 0;
        };

        const view = { width: 1, height: 1, camZ: 10, floorY: -CARD_H * 0.72 };
        const parallax = { tx: 0, ty: 0, cx: 0, cy: 0, fy: 0 };
        let placed = false;
        let visible = true;
        let alive = true;
        let raf = 0;
        let lastTime = performance.now();
        let simTime = 0;
        let hovering = false;
        let press = null;
        const reduced = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false;

        const controls = [];
        const mouth = new THREE.Vector3();
        const tuck = new THREE.Vector3();
        const curve = new THREE.CatmullRomCurve3(controls, false, 'centripetal');
        const points = Array.from({ length: SAMPLES }, () => new THREE.Vector3());
        const sides = Array.from({ length: SAMPLES }, () => new THREE.Vector3());
        const bends = BAND_BEND.map(a => [Math.cos(a), Math.sin(a)]);
        const work = { tangent: new THREE.Vector3(), toCamera: new THREE.Vector3(), basis: new THREE.Matrix4(), up: new THREE.Vector3(), across: new THREE.Vector3(), facing: new THREE.Vector3(), end: new THREE.Vector3() };

        const updateBand = () => {
          const hang = sim.nodes[JOINTS];
          const reach = EYELET_RADIUS + CLAMP_BODY + 0.05;
          let guide = JOINTS - 1;
          while (guide > 0 && sim.nodes[guide].distanceTo(hang) < reach * 1.1) guide--;
          const axis = work.up.subVectors(sim.nodes[guide], hang);
          if (axis.lengthSq() < 1e-8) axis.set(0, 1, 0).applyQuaternion(sim.body.quaternion);
          axis.normalize();
          mouth.copy(hang).addScaledVector(axis, reach);
          tuck.copy(hang).addScaledVector(axis, EYELET_RADIUS + CLAMP_BODY * 0.35);
          controls.length = 0;
          for (let i = 0; i <= guide; i++) controls.push(sim.nodes[i]);
          controls.push(mouth, tuck);
          curve.updateArcLengths();
          for (let i = 0; i < SAMPLES; i++) curve.getPointAt(i / (SAMPLES - 1), points[i]);
          const len = curve.getLength();
          const held = 1 - mouth.distanceTo(tuck) / Math.max(len, 0.001);
          const posAttr = bandGeom.getAttribute('position');
          const nrmAttr = bandGeom.getAttribute('normal');
          const uvAttr = bandGeom.getAttribute('uv');
          const restLen = sim.rest * JOINTS;
          const repeats = restLen / (STRAP_WIDTH * tileRatio);
          const bw = STRAP_WIDTH / Math.pow(Math.max(1, len / Math.max(restLen, 0.001)), 0.35);
          const { tangent, toCamera, across, facing } = work;
          for (let i = 0; i < SAMPLES; i++) {
            tangent.subVectors(points[Math.min(SAMPLES - 1, i + 1)], points[Math.max(0, i - 1)]);
            if (tangent.lengthSq() < 1e-12) tangent.set(0, -1, 0);
            tangent.normalize();
            toCamera.subVectors(camera.position, points[i]).normalize();
            const side = sides[i].crossVectors(toCamera, tangent);
            if (side.lengthSq() < 1e-10) side.copy(i > 0 ? sides[i - 1] : sc.a.set(1, 0, 0));
            side.normalize();
            if (i > 0 && side.dot(sides[i - 1]) < 0) side.negate();
            const angle = -sim.twist * Math.pow(Math.min(1, i / (SAMPLES - 1) / held), 1.3);
            facing.crossVectors(tangent, side);
            across.copy(side).multiplyScalar(Math.cos(angle)).addScaledVector(facing, Math.sin(angle));
            facing.crossVectors(tangent, across);
            const p = points[i];
            const v = (1 - i / (SAMPLES - 1)) * repeats;
            for (let c = 0; c < cols; c++) {
              const k = i * cols + c;
              const offset = (BAND_COLUMNS[c] - 0.5) * bw;
              const [bCos, bSin] = bends[c];
              posAttr.setXYZ(k, p.x + across.x * offset, p.y + across.y * offset, p.z + across.z * offset);
              nrmAttr.setXYZ(k, facing.x * bCos + across.x * bSin, facing.y * bCos + across.y * bSin, facing.z * bCos + across.z * bSin);
              uvAttr.setXY(k, BAND_COLUMNS[c], v);
            }
          }
          work.end.copy(across);
          posAttr.needsUpdate = true; nrmAttr.needsUpdate = true; uvAttr.needsUpdate = true;
          across.copy(work.end).addScaledVector(axis, -work.end.dot(axis)).normalize();
          facing.crossVectors(across, axis).normalize();
          work.basis.makeBasis(across, axis, facing);
          clampGroup.quaternion.setFromRotationMatrix(work.basis);
          clampGroup.position.copy(hang);
        };

        const renderScene = () => {
          cardGroup.position.copy(sim.body.position);
          cardGroup.quaternion.copy(sim.body.quaternion);
          updateBand();
          const lift = Math.max(0, sim.body.position.y + 0.12);
          const sScale = clamp(1.02 - lift * 0.12 + sim.body.position.z * 0.08, 0.65, 1.24);
          floorShadow.position.set(sim.body.position.x * 0.9, view.floorY, sim.body.position.z * 0.6);
          floorShadow.scale.set(sScale, sScale, 1);
          shadowMat.opacity = clamp(0.64 - lift * 0.14, 0.22, 0.68);
          camera.position.set(parallax.cx, parallax.cy + parallax.fy, view.camZ);
          camera.lookAt(parallax.cx * 0.25, parallax.fy * 0.55, 0);
          renderer.render(scene, camera);
        };

        const physics = {
          gravity: 40, hold: 154, stiffness: 1600, spring: 40, bandDamping: 30.4,
          linearDrag: 1, angularDrag: 1.73, air: 0.15, broadside: 0.5, spinAir: 0.03,
          nodeDrag: 2, nodeAir: 0.2, twist: 30, twistDamping: 3, grip: 40, gripDamping: 6,
          breeze: reduced ? 0 : 0.45
        };

        const tick = (now) => {
          raf = 0;
          if (!alive) return;
          const dt = Math.min(1 / 30, Math.max(1 / 240, (now - lastTime) / 1000));
          lastTime = now;
          simTime += dt;
          const steps = Math.max(1, Math.ceil(dt / MAX_STEP - 1e-6));
          const h = dt / steps;
          const { nodes, previous, velocities, body } = sim;
          const windScale = state.photoFraming ? 0.06 : 1;
          const windX = windScale * physics.breeze * (Math.sin(simTime * 0.53) * 0.7 + Math.sin(simTime * 1.31 + 1.7) * 0.3) * 3;
          const windZ = windScale * physics.breeze * Math.sin(simTime * 0.37 + 0.6) * 2;
          const grab = sim.grab;
          if (!grab && sim.turn === 0) {
            sim.twist = Math.atan2(Math.sin(sim.twist), Math.cos(sim.twist));
          }
          const pin = sc.pin;
          const nDrag = Math.exp(-physics.nodeDrag * h);
          const lDrag = Math.exp(-physics.linearDrag * h);
          const aDrag = Math.exp(-physics.angularDrag * h);

          for (let s = 0; s < steps; s++) {
            for (let i = 1; i < JOINTS; i++) {
              const v = velocities[i];
              v.y -= physics.gravity * h; v.x += windX * h; v.z += windZ * h;
              previous[i].copy(nodes[i]); nodes[i].addScaledVector(v, h);
            }
            body.previous.copy(body.position);
            body.previousQuaternion.copy(body.quaternion);
            const q = body.quaternion;
            if (grab) {
              const turn = sc.q.copy(grab.rotation).multiply(sc.r.copy(q).invert());
              if (turn.w < 0) turn.set(-turn.x, -turn.y, -turn.z, -turn.w);
              const torque = sc.a.set(turn.x, turn.y, turn.z).multiplyScalar(2 * physics.grip).addScaledVector(body.angular, -physics.gripDamping);
              body.angular.addScaledVector(applyInvInertia(body, torque, sc.b), h);
            }
            const up = sc.a.set(0, 1, 0).applyQuaternion(q);
            const front = sc.b.set(-up.x * up.z, -up.y * up.z, 1 - up.z * up.z);
            if (front.lengthSq() > 1e-3) {
              const facing = sc.d.set(0, 0, 1).applyQuaternion(q);
              const raw = Math.atan2(sc.e.crossVectors(front, facing).dot(up), front.dot(facing));
              let turned = raw - sim.twistRaw;
              if (turned > Math.PI) turned -= Math.PI * 2;
              else if (turned < -Math.PI) turned += Math.PI * 2;
              sim.twist += turned; sim.twistRaw = raw;
            }
            if (!grab) {
              const spin = body.angular.dot(up);
              const twistStiff = state.photoFraming ? 180 : physics.twist;
              const twistDamp = state.photoFraming ? 18 : physics.twistDamping;
              body.angular.addScaledVector(up, (twistStiff * (sim.turn - sim.twist) - twistDamp * spin) * h);
              if (state.photoFraming) {
                body.velocity.x *= Math.exp(-5 * h);
                body.angular.x *= Math.exp(-7 * h);
                body.angular.z *= Math.exp(-7 * h);
              }
            }
            body.velocity.y -= physics.gravity * h;
            body.velocity.x += windX * 0.35 * h; body.velocity.z += windZ * 0.35 * h;
            body.position.addScaledVector(body.velocity, h);
            rotateBody(body.quaternion, sc.f.copy(body.angular).multiplyScalar(h));

            sim.impulses.fill(0);
            if (grab) pin.lerpVectors(grab.from, grab.target, (s + 1) / steps);
            for (let iter = 0; iter < ITERATIONS; iter++) {
              for (let i = 0; i < JOINTS; i++) solveSegment(i, h, physics);
              if (grab) solvePin(body, grab, pin);
            }

            for (let i = 1; i < JOINTS; i++) {
              const v = velocities[i].subVectors(nodes[i], previous[i]).divideScalar(h).multiplyScalar(nDrag);
              v.multiplyScalar(1 / (1 + physics.nodeAir * v.length() * h));
            }
            body.velocity.subVectors(body.position, body.previous).divideScalar(h);
            const dq = sc.q.copy(body.previousQuaternion).invert().premultiply(body.quaternion);
            body.angular.set(dq.x, dq.y, dq.z).multiplyScalar((2 / h) * (dq.w < 0 ? -1 : 1));
            const nrm = sc.a.set(0, 0, 1).applyQuaternion(body.quaternion);
            const across = body.velocity.dot(nrm);
            const along = sc.b.copy(body.velocity).addScaledVector(nrm, -across);
            along.multiplyScalar(1 / (1 + physics.air * along.length() * h));
            body.velocity.copy(along).addScaledVector(nrm, across / (1 + physics.broadside * Math.abs(across) * h)).multiplyScalar(lDrag);
            body.angular.multiplyScalar(aDrag / (1 + physics.spinAir * body.angular.length() * h));
            nodes[JOINTS].copy(body.hang).applyQuaternion(body.quaternion).add(body.position);
            for (let i = 0; i < JOINTS; i++) sim.lengths[i] = nodes[i].distanceTo(nodes[i + 1]);
          }
          if (grab) grab.from.copy(grab.target);
          const targetFy = state.photoFraming ? -0.62 : 0;
          const lerpRate = reduced ? 1 : clamp(dt * 8, 0.05, 0.25);
          parallax.cx += ((reduced ? 0 : parallax.tx) - parallax.cx) * lerpRate;
          parallax.cy += ((reduced ? 0 : parallax.ty) - parallax.cy) * lerpRate;
          parallax.fy += (targetFy - parallax.fy) * lerpRate;
          renderScene();
          if (visible && alive) raf = requestAnimationFrame(tick);
        };

        const startLoop = () => {
          if (raf || !visible || !alive) return;
          lastTime = performance.now();
          raf = requestAnimationFrame(tick);
        };

        const frameView = () => {
          const aspect = view.width / view.height;
          let viewHeight = CARD_H / 0.58;
          if (viewHeight * aspect < CARD_W / 0.72) viewHeight = (CARD_W / 0.72) / aspect;
          view.camZ = viewHeight / 2 / Math.tan((FOV * Math.PI) / 360);
          view.floorY = -viewHeight * 0.43;
          rebuildAlcove(viewHeight * aspect, viewHeight, view.camZ);
          camera.aspect = aspect;
          camera.position.set(parallax.cx, parallax.cy + parallax.fy, view.camZ);
          camera.lookAt(parallax.cx * 0.25, parallax.fy * 0.55, 0);
          camera.updateProjectionMatrix();
          camera.updateMatrixWorld();
          foilUniforms.foilKey.value.set(-2.5, 4, 6).normalize().transformDirection(camera.matrixWorldInverse);
          foilUniforms.foilFill.value.set(3, -1, 4).normalize().transformDirection(camera.matrixWorldInverse);
          foilUniforms.foilTop.value.set(0.5, 4.5, 8).normalize().transformDirection(camera.matrixWorldInverse);
          const anchorY = viewHeight / 2 + 0.16;
          const cardTop = viewHeight / 2 - viewHeight * 0.25;
          const hangTop = cardTop + (hangY - CARD_H / 2);
          sim.anchor.set(0, anchorY, 0);
          sim.rest = (anchorY - hangTop) / JOINTS;
          sim.nodes[0].copy(sim.anchor);
          sim.previous[0].copy(sim.anchor);
          if (!placed) { placeHanging(!reduced); placed = true; }
        };

        const applyState = () => {
          const th = LANYARD_THEMES[state.theme] || LANYARD_THEMES.editorial;
          paintFrontFace(frontCanvas, state.user);
          paintBackFace(backCanvas, state.user, state.stats);
          frontTexture.needsUpdate = true;
          backTexture.needsUpdate = true;
          edgeMaterial.color.set(th.edge);
          const f = FINISHES[state.finish] || FINISHES.glossy;
          [frontMaterial, backMaterial].forEach((m) => {
            m.roughness = f.roughness; m.metalness = f.metalness;
            m.clearcoat = f.clearcoat; m.clearcoatRoughness = f.clearcoatRoughness; m.anisotropy = f.anisotropy;
          });
          foilUniforms.foilStrength.value = f.foil;
          const met = METALS[state.metal] || METALS.silver;
          metalMaterial.color.set(met.color);
          metalMaterial.roughness = met.roughness;
        };

        const raycaster = new THREE.Raycaster();
        const pointer = new THREE.Vector2();
        const toPointer = (ev) => {
          const rect = canvas.getBoundingClientRect();
          pointer.set(((ev.clientX - rect.left) / rect.width) * 2 - 1, -((ev.clientY - rect.top) / rect.height) * 2 + 1);
          raycaster.setFromCamera(pointer, camera);
        };
        const pickCard = () => {
          cardGroup.updateMatrixWorld();
          return raycaster.intersectObjects([bodyMesh, frontMesh, backMesh], false)[0] || null;
        };
        const flipAt = (pt) => {
          const up = sc.a.set(0, 1, 0).applyQuaternion(sim.body.quaternion);
          let dir = sim.turn > 0 ? -1 : 1;
          if (sim.turn === 0 && pt) {
            const away = sc.c.subVectors(pt, camera.position).normalize();
            dir = sc.b.subVectors(pt, sim.body.position).cross(away).dot(up) < 0 ? -1 : 1;
          }
          sim.turn = sim.turn === 0 ? Math.PI * dir : 0;
          sim.body.angular.addScaledVector(up, FLIP_SPIN * dir);
          startLoop();
        };

        canvas.style.touchAction = 'pan-y';
        canvas.addEventListener('pointerdown', (e) => {
          if (e.button > 0) return;
          toPointer(e);
          const hit = pickCard();
          if (!hit) return;
          sim.grab = {
            local: hit.point.clone().sub(sim.body.position).applyQuaternion(sim.body.quaternion.clone().invert()),
            rotation: sim.body.quaternion.clone(),
            reach: hit.distance,
            from: hit.point.clone(),
            target: hit.point.clone()
          };
          press = { x: e.clientX, y: e.clientY, t: performance.now(), point: hit.point.clone() };
          canvas.setPointerCapture?.(e.pointerId);
          canvas.style.cursor = 'grabbing';
          e.preventDefault();
          startLoop();
        });
        canvas.addEventListener('pointermove', (e) => {
          toPointer(e);
          if (sim.grab) {
            if (press && Math.hypot(e.clientX - press.x, e.clientY - press.y) > 6) press = null;
            raycaster.ray.at(sim.grab.reach, sim.grab.target);
            startLoop();
            return;
          }
          if (!reduced && e.pointerType !== 'touch') {
            parallax.tx = pointer.x * 0.19;
            parallax.ty = pointer.y * 0.11;
            startLoop();
          }
          if (e.pointerType === 'touch') return;
          hovering = !!pickCard();
          canvas.style.cursor = hovering ? 'grab' : '';
        });
        canvas.addEventListener('pointerleave', () => {
          parallax.tx = 0;
          parallax.ty = 0;
        });
        const endGrab = (e) => {
          if (!sim.grab) return;
          sim.grab = null;
          if (press && e.type === 'pointerup' && performance.now() - press.t < 450) flipAt(press.point);
          press = null;
          canvas.releasePointerCapture?.(e.pointerId);
          canvas.style.cursor = hovering && e.pointerType !== 'touch' ? 'grab' : '';
        };
        canvas.addEventListener('pointerup', endGrab);
        canvas.addEventListener('pointercancel', endGrab);
        canvas.addEventListener('lostpointercapture', endGrab);

        const resize = () => {
          view.width = Math.max(1, stage.clientWidth);
          view.height = Math.max(1, stage.clientHeight);
          renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
          renderer.setSize(view.width, view.height, false);
          frameView();
          renderScene();
        };
        const ro = new ResizeObserver(resize);
        ro.observe(stage);
        const io = new IntersectionObserver(([entry]) => {
          visible = entry.isIntersecting;
          if (visible) startLoop();
        });
        io.observe(stage);

        applyState();
        resize();
        startLoop();

        return {
          update() { applyState(); renderScene(); },
          resize() { resize(); },
          nudgeRight() {
            if (reduced) return;
            sim.body.velocity.x += 5.2;
            sim.body.angular.z -= 2.3;
            startLoop();
          },
          hopEntrance() {
            if (reduced) { renderScene(); return; }
            sim.turn = 0;
            sim.twist = Math.atan2(Math.sin(sim.twist), Math.cos(sim.twist));
            sim.body.position.y += 0.16;
            sim.body.velocity.set(3.8, 5.2, 1.4);
            sim.body.angular.set(0.18, 0, -2.2);
            const tip = Math.max(1, JOINTS - 1);
            sim.velocities[tip].x += 1.4;
            sim.velocities[tip].y += 1.8;
            startLoop();
          },
          straighten() {
            sim.turn = 0;
            sim.twist = Math.atan2(Math.sin(sim.twist), Math.cos(sim.twist));
            sim.body.angular.y = 0;
            if (reduced) {
              placeHanging(false);
              renderScene();
              return;
            }
            startLoop();
          },
          flip() { flipAt(null); },
          dispose() {
            alive = false;
            cancelAnimationFrame(raf);
            ro.disconnect(); io.disconnect();
            alcoveGroup.children.slice().forEach((ch) => {
              if (ch.geometry && ch.geometry !== bookUnitGeom) ch.geometry.dispose();
            });
            [bodyGeom, faceGeom, clampGeom, bandGeom, shadowGeom, bookUnitGeom].forEach(g => g.dispose());
            [frontMaterial, backMaterial, edgeMaterial, metalMaterial, bandMaterial, shadowMat, wallMat, shelfMat, shelfTrimMat, ledMat, bookMat].forEach(m => m.dispose());
            [frontTexture, backTexture, strapTexture, shadowTex, wallTex, bookTex].forEach(t => t.dispose());
            environment.dispose();
            renderer.dispose();
            canvas.remove();
          }
        };
      }

      const ghostDock = document.getElementById('lanyardGhostDock');
      const popTheme = document.getElementById('lanyardPopoverTheme');
      const popPhoto = document.getElementById('lanyardPopoverPhoto');
      const popFinish = document.getElementById('lanyardPopoverFinish');
      const btnTheme = document.getElementById('lanyardThemeTrigger');
      const btnPhoto = document.getElementById('lanyardPhotoTrigger');
      const btnFinish = document.getElementById('lanyardFinishTrigger');
      const photoInput = document.getElementById('lanyardPhotoInput');
      const zoomRange = document.getElementById('lanyardZoomRange');
      const panYRange = document.getElementById('lanyardPanYRange');
      const panXRange = document.getElementById('lanyardPanXRange');
      const zoomValEl = document.getElementById('lanyardZoomVal');
      const panYValEl = document.getElementById('lanyardPanYVal');
      const panXValEl = document.getElementById('lanyardPanXVal');
      const zoomOutBtn = document.getElementById('lanyardZoomOut');
      const zoomInBtn = document.getElementById('lanyardZoomIn');
      const centerPhotoBtn = document.getElementById('lanyardCenterPhotoBtn');
      const resetPhotoBtn = document.getElementById('lanyardResetPhotoBtn');
      const photoHintEl = document.getElementById('lanyardPhotoHint');

      function syncSliderVars(slider) {
        if (!slider) return;
        slider.style.setProperty('--attr-min', slider.min || '0');
        slider.style.setProperty('--attr-max', slider.max || '100');
        slider.style.setProperty('--control-value', slider.value);
      }

      function syncPhotoControlsUI() {
        const hasImg = Boolean(state.photoImg);
        const z = clampNum(Number(state.photoMeta?.zoom) || 1, 1, 2.6);
        const oy = clampNum(Number(state.photoMeta?.offsetY) || 0, -100, 100);
        const ox = clampNum(Number(state.photoMeta?.offsetX) || 0, -100, 100);
        if (zoomRange) {
          zoomRange.value = z.toFixed(2);
          zoomRange.disabled = !hasImg;
          zoomRange.setAttribute('aria-valuetext', z.toFixed(2) + 'x');
          syncSliderVars(zoomRange);
        }
        if (panYRange) {
          panYRange.value = String(Math.round(oy));
          panYRange.disabled = !hasImg;
          panYRange.setAttribute('aria-valuetext', Math.round(oy) + '%');
          syncSliderVars(panYRange);
        }
        if (panXRange) {
          panXRange.value = String(Math.round(ox));
          panXRange.disabled = !hasImg;
          panXRange.setAttribute('aria-valuetext', Math.round(ox) + '%');
          syncSliderVars(panXRange);
        }
        if (zoomOutBtn) zoomOutBtn.disabled = !hasImg || z <= 1.01;
        if (zoomInBtn) zoomInBtn.disabled = !hasImg || z >= 2.59;
        if (centerPhotoBtn) centerPhotoBtn.disabled = !hasImg;
        if (resetPhotoBtn) resetPhotoBtn.disabled = !hasImg;
        if (zoomValEl) zoomValEl.textContent = z.toFixed(2) + 'x';
        if (panYValEl) panYValEl.textContent = (oy > 0 ? '+' : '') + Math.round(oy) + '%';
        if (panXValEl) panXValEl.textContent = (ox > 0 ? '+' : '') + Math.round(ox) + '%';
        if (photoHintEl) {
          photoHintEl.hidden = hasImg;
          photoHintEl.textContent = hasImg ? '' : 'Unggah foto untuk mengatur zoom & posisi bingkai.';
        }
      }

      function closePopovers() {
        [popTheme, popPhoto, popFinish].forEach(p => p?.classList.remove('is-open'));
        [btnTheme, btnPhoto, btnFinish].forEach(b => b?.setAttribute('aria-expanded', 'false'));
        ghostDock?.classList.remove('is-open');
        state.photoFraming = false;
      }

      function openPopover(pop, btn) {
        closePopovers();
        if (pop && btn) {
          pop.classList.add('is-open');
          btn.setAttribute('aria-expanded', 'true');
          ghostDock?.classList.add('is-open');
          state.photoFraming = (pop === popPhoto);
          if (state.photoFraming) {
            syncPhotoControlsUI();
            activeController?.straighten?.();
          }
        }
      }

      function togglePopover(pop, btn) {
        const wasOpen = pop?.classList.contains('is-open');
        closePopovers();
        if (!wasOpen && pop && btn) openPopover(pop, btn);
      }

      btnTheme?.addEventListener('click', (e) => { e.stopPropagation(); togglePopover(popTheme, btnTheme); });
      btnPhoto?.addEventListener('click', (e) => { e.stopPropagation(); togglePopover(popPhoto, btnPhoto); });
      btnFinish?.addEventListener('click', (e) => { e.stopPropagation(); togglePopover(popFinish, btnFinish); });
      document.getElementById('lanyardUploadTrigger')?.addEventListener('click', () => { photoInput?.click(); });
      document.addEventListener('click', (e) => {
        if (!e.target.closest('.lanyard-popover, .lanyard-ghost-dock')) closePopovers();
      });
      document.addEventListener('keydown', (e) => {
        if (e.key === 'Escape') closePopovers();
      });

      const applyPhotoTransform = () => {
        savePhotoMeta();
        syncPhotoControlsUI();
        activeController?.update();
      };

      zoomRange?.addEventListener('input', () => {
        state.photoMeta.zoom = clampNum(parseFloat(zoomRange.value) || 1, 1, 2.6);
        applyPhotoTransform();
      });
      panYRange?.addEventListener('input', () => {
        state.photoMeta.offsetY = clampNum(parseFloat(panYRange.value) || 0, -100, 100);
        applyPhotoTransform();
      });
      panXRange?.addEventListener('input', () => {
        state.photoMeta.offsetX = clampNum(parseFloat(panXRange.value) || 0, -100, 100);
        applyPhotoTransform();
      });
      zoomOutBtn?.addEventListener('click', () => {
        state.photoMeta.zoom = clampNum(Number((state.photoMeta.zoom - 0.15).toFixed(2)), 1, 2.6);
        applyPhotoTransform();
      });
      zoomInBtn?.addEventListener('click', () => {
        state.photoMeta.zoom = clampNum(Number((state.photoMeta.zoom + 0.15).toFixed(2)), 1, 2.6);
        applyPhotoTransform();
      });
      centerPhotoBtn?.addEventListener('click', () => {
        state.photoMeta = { zoom: 1, offsetX: 0, offsetY: 0 };
        applyPhotoTransform();
        showToast('Posisi & zoom foto dikembalikan ke tengah');
      });

      photoInput?.addEventListener('change', (e) => {
        const file = e.target.files && e.target.files[0];
        if (!file) return;
        const reader = new FileReader();
        reader.onload = () => {
          const img = new Image();
          img.onload = () => {
            const maxDim = 512;
            const sc = Math.min(1, maxDim / Math.max(img.width, img.height));
            const c = document.createElement('canvas');
            c.width = Math.max(1, Math.round(img.width * sc));
            c.height = Math.max(1, Math.round(img.height * sc));
            const cx = c.getContext('2d');
            cx?.drawImage(img, 0, 0, c.width, c.height);
            const compactUrl = c.toDataURL('image/jpeg', 0.86);
            try { localStorage.setItem(photoKeyFor(state.user), compactUrl); } catch {}
            window.persistLanyardAvatar?.(compactUrl);
            state.photoImg = img;
            state.photoMeta = { zoom: 1, offsetX: 0, offsetY: 0 };
            savePhotoMeta();
            syncPhotoControlsUI();
            activeController?.update();
            activeController?.nudgeRight?.();
            openPopover(popPhoto, btnPhoto);
            showToast('Foto kartu Lanyard diperbarui');
          };
          img.src = reader.result;
        };
        reader.readAsDataURL(file);
        e.target.value = '';
      });

      window.resetLanyardPhoto = () => {
        try {
          localStorage.removeItem(photoKeyFor(state.user));
          localStorage.removeItem(photoMetaKeyFor(state.user));
        } catch {}
        state.photoImg = null;
        state.photoMeta = { zoom: 1, offsetX: 0, offsetY: 0 };
        syncPhotoControlsUI();
        activeController?.update();
        activeController?.nudgeRight?.();
        window.persistLanyardAvatar?.('');
        showToast('Foto kartu dikembalikan ke avatar default');
      };

      resetPhotoBtn?.addEventListener('click', () => { window.resetLanyardPhoto(); });
      window.openLanyardPhotoEditor = () => { openPopover(popPhoto, btnPhoto); };
      window.setLanyardProfileDraft = (draft) => {
        state.cardProfile = draft || {};
        activeController?.update();
      };
      window.resetLanyardIdentity = () => {
        state.cardProfile = {};
        activeController?.update();
        activeController?.nudgeRight?.();
      };
      window.nudgeLanyardCard = () => {
        activeController?.nudgeRight?.();
      };

      document.getElementById('lanyardFlipBtn')?.addEventListener('click', () => { closePopovers(); activeController?.flip(); });
      document.querySelectorAll('[data-lanyard-theme]').forEach((btn) => {
        btn.addEventListener('click', () => {
          state.theme = btn.dataset.lanyardTheme;
          document.querySelectorAll('[data-lanyard-theme]').forEach(b => {
            const active = b === btn;
            b.classList.toggle('active', active);
            b.setAttribute('aria-pressed', String(active));
          });
          activeController?.update();
          activeController?.nudgeRight?.();
          closePopovers();
        });
      });
      document.querySelectorAll('[data-lanyard-finish]').forEach((btn) => {
        btn.addEventListener('click', () => {
          state.finish = btn.dataset.lanyardFinish;
          document.querySelectorAll('[data-lanyard-finish]').forEach(b => {
            const active = b === btn;
            b.classList.toggle('active', active);
            b.setAttribute('aria-pressed', String(active));
          });
          activeController?.update();
        });
      });
      document.querySelectorAll('[data-lanyard-metal]').forEach((btn) => {
        btn.addEventListener('click', () => {
          state.metal = btn.dataset.lanyardMetal;
          document.querySelectorAll('[data-lanyard-metal]').forEach(b => {
            const active = b === btn;
            b.classList.toggle('active', active);
            b.setAttribute('aria-pressed', String(active));
          });
          activeController?.update();
        });
      });

      window.downloadLanyardPass = () => {
        const tmp = document.createElement('canvas');
        tmp.width = FACE_WIDTH;
        tmp.height = FACE_HEIGHT;
        paintFrontFace(tmp, state.user);
        const link = document.createElement('a');
        link.href = tmp.toDataURL('image/png');
        link.download = 'gin-books-id-' + ((state.user && state.user.username) || 'member') + '.png';
        link.click();
      };

      window.mountProfileLanyard = async (user, stats, enter = false) => {
        const userChanged = !state.user || (user && state.user.username !== user.username);
        state.user = user;
        state.stats = stats;
        if (userChanged) {
          loadStoredCardProfile(user);
          loadStoredPhotoMeta(user);
          loadStoredPhoto(user);
        }
        syncPhotoControlsUI();
        const stage = document.getElementById('lanyardStage');
        if (!stage) return;
        if (activeController) {
          activeController.update();
          if (enter) {
            requestAnimationFrame(() => {
              activeController?.resize?.();
              activeController?.hopEntrance?.();
            });
          }
          return;
        }
        activeController = mountFallbackLanyard(stage, true);
        try {
          const threeCtrl = await createThreeLanyard(stage);
          if (threeCtrl && stage.isConnected) {
            activeController?.dispose();
            activeController = threeCtrl;
            if (enter) {
              requestAnimationFrame(() => {
                activeController?.resize?.();
                activeController?.hopEntrance?.();
              });
            }
          }
        } catch {
          // Keeps interactive spring fallback active without console error spam
        }
      };
    })();
