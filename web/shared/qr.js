// SPDX-License-Identifier: AGPL-3.0-or-later
// Pure-JS Zero-Dependency ISO/IEC 18004 QR Code SVG Generator (Versions 1..12, EC Level L, up to 367 UTF-8 bytes)
(function () {
  const EXP = new Uint8Array(512);
  const LOG = new Uint8Array(256);
  let x = 1;
  for (let i = 0; i < 255; i++) {
    EXP[i] = x;
    LOG[x] = i;
    x <<= 1;
    if (x & 0x100) x ^= 0x11d;
  }
  for (let i = 255; i < 512; i++) EXP[i] = EXP[i - 255];

  function gfMul(a, b) {
    return (a === 0 || b === 0) ? 0 : EXP[LOG[a] + LOG[b]];
  }

  function rsGenPoly(deg) {
    let poly = [1];
    for (let i = 0; i < deg; i++) {
      const next = new Array(poly.length + 1).fill(0);
      for (let j = 0; j < poly.length; j++) {
        next[j] ^= poly[j];
        next[j + 1] ^= gfMul(poly[j], EXP[i]);
      }
      poly = next;
    }
    return poly;
  }

  function rsEncode(data, eccLen) {
    const gen = rsGenPoly(eccLen);
    const res = new Uint8Array(data.length + eccLen);
    res.set(data);
    for (let i = 0; i < data.length; i++) {
      const coef = res[i];
      if (coef !== 0) {
        for (let j = 1; j < gen.length; j++) res[i + j] ^= gfMul(gen[j], coef);
      }
    }
    return res.slice(data.length);
  }

  // ISO/IEC 18004 Level-L spec table for Versions 1..12:
  // [ver, dataCap, eccPerBlock, group1Blocks, group1Data, group2Blocks, group2Data, alignCoords]
  const SPECS = [
    [1,  19,  7, 1, 19, 0,  0, []],
    [2,  34, 10, 1, 34, 0,  0, [6, 18]],
    [3,  55, 15, 1, 55, 0,  0, [6, 22]],
    [4,  80, 20, 1, 80, 0,  0, [6, 26]],
    [5, 108, 26, 1, 108, 0, 0, [6, 30]],
    [6, 136, 18, 2, 68, 0,  0, [6, 34]],
    [7, 156, 20, 2, 78, 0,  0, [6, 22, 38]],
    [8, 194, 24, 2, 97, 0,  0, [6, 24, 42]],
    [9, 232, 30, 2, 116, 0, 0, [6, 26, 46]],
    [10, 274, 18, 2, 68, 2, 69, [6, 28, 50]],
    [11, 324, 20, 4, 81, 0,  0, [6, 30, 54]],
    [12, 370, 24, 2, 92, 2, 93, [6, 32, 58]],
  ];

  function pickSpec(byteLen) {
    for (let i = 0; i < SPECS.length; i++) {
      const sp = SPECS[i];
      const ver = sp[0];
      const dataCap = sp[1];
      const countBits = ver <= 9 ? 8 : 16;
      const neededBits = 4 + countBits + byteLen * 8;
      if (neededBits <= dataCap * 8) return sp;
    }
    return null;
  }

  function formatBits(ecLevelBits, maskPattern) {
    const data = (ecLevelBits << 3) | maskPattern;
    let rem = data << 10;
    const gen = 0x537;
    for (let i = 14; i >= 10; i--) {
      if ((rem >> i) & 1) rem ^= gen << (i - 10);
    }
    return ((data << 10) | rem) ^ 0x5412;
  }

  function versionBits(ver) {
    let rem = ver << 12;
    const gen = 0x1f25;
    for (let i = 17; i >= 12; i--) {
      if ((rem >> i) & 1) rem ^= gen << (i - 12);
    }
    return (ver << 12) | rem;
  }

  function generateSVG(text, px) {
    px = px || 168;
    const bytes = new TextEncoder().encode(String(text || ''));
    const sp = pickSpec(bytes.length);
    if (!sp) {
      return '';
    }
    const [ver, dataCap, eccLen, g1Cnt, g1Data, g2Cnt, g2Data, alignCoords] = sp;
    const size = ver * 4 + 17;
    const countBits = ver <= 9 ? 8 : 16;

    // 1. Build Byte-Mode data codewords
    const bits = [];
    const pushBits = (val, len) => {
      for (let i = len - 1; i >= 0; i--) bits.push((val >> i) & 1);
    };
    pushBits(0b0100, 4);
    pushBits(bytes.length, countBits);
    for (let i = 0; i < bytes.length; i++) pushBits(bytes[i], 8);

    const maxBits = dataCap * 8;
    for (let i = 0; i < 4 && bits.length < maxBits; i++) bits.push(0);
    while (bits.length % 8 !== 0) bits.push(0);

    const dataCW = new Uint8Array(dataCap);
    const usedBytes = bits.length / 8;
    for (let i = 0; i < usedBytes; i++) {
      let b = 0;
      for (let j = 0; j < 8; j++) b = (b << 1) | bits[i * 8 + j];
      dataCW[i] = b;
    }
    let padIdx = 0;
    for (let i = usedBytes; i < dataCap; i++) {
      dataCW[i] = (padIdx++ % 2 === 0) ? 0xEC : 0x11;
    }

    // 2. Split into blocks, compute Reed-Solomon ECC, and interleave
    const dataBlocks = [];
    const eccBlocks = [];
    let offset = 0;
    for (let i = 0; i < g1Cnt; i++) {
      const blk = dataCW.slice(offset, offset + g1Data);
      offset += g1Data;
      dataBlocks.push(blk);
      eccBlocks.push(rsEncode(blk, eccLen));
    }
    for (let i = 0; i < g2Cnt; i++) {
      const blk = dataCW.slice(offset, offset + g2Data);
      offset += g2Data;
      dataBlocks.push(blk);
      eccBlocks.push(rsEncode(blk, eccLen));
    }

    const allCW = [];
    const maxBlockLen = Math.max(g1Data, g2Data);
    for (let i = 0; i < maxBlockLen; i++) {
      for (let b = 0; b < dataBlocks.length; b++) {
        if (i < dataBlocks[b].length) allCW.push(dataBlocks[b][i]);
      }
    }
    for (let i = 0; i < eccLen; i++) {
      for (let b = 0; b < eccBlocks.length; b++) {
        allCW.push(eccBlocks[b][i]);
      }
    }

    // 3. Allocate matrix & draw function patterns
    const mat = Array.from({ length: size }, () => new Int8Array(size));
    const isFunc = Array.from({ length: size }, () => new Uint8Array(size));
    const setMod = (r, c, dark, fn) => {
      if (r >= 0 && r < size && c >= 0 && c < size) {
        mat[r][c] = dark ? 1 : -1;
        if (fn) isFunc[r][c] = 1;
      }
    };

    const drawFinder = (r0, c0) => {
      for (let r = -1; r <= 7; r++) {
        for (let c = -1; c <= 7; c++) {
          const inOuter = r >= 0 && r <= 6 && c >= 0 && c <= 6;
          const border = r === 0 || r === 6 || c === 0 || c === 6;
          const core = r >= 2 && r <= 4 && c >= 2 && c <= 4;
          setMod(r0 + r, c0 + c, inOuter && (border || core), true);
        }
      }
    };
    drawFinder(0, 0);
    drawFinder(0, size - 7);
    drawFinder(size - 7, 0);

    // Alignment patterns
    if (alignCoords.length > 0) {
      const last = alignCoords[alignCoords.length - 1];
      for (let i = 0; i < alignCoords.length; i++) {
        for (let j = 0; j < alignCoords.length; j++) {
          const ar = alignCoords[i];
          const ac = alignCoords[j];
          if ((ar === 6 && ac === 6) || (ar === 6 && ac === last) || (ar === last && ac === 6)) {
            continue;
          }
          for (let r = -2; r <= 2; r++) {
            for (let c = -2; c <= 2; c++) {
              const d = Math.max(Math.abs(r), Math.abs(c));
              setMod(ar + r, ac + c, d === 0 || d === 2, true);
            }
          }
        }
      }
    }

    // Timing patterns
    for (let i = 8; i < size - 8; i++) {
      setMod(6, i, i % 2 === 0, true);
      setMod(i, 6, i % 2 === 0, true);
    }

    // Dark module & reserve format info areas
    setMod(size - 8, 8, true, true);
    for (let i = 0; i < 9; i++) {
      isFunc[8][i] = 1;
      isFunc[i][8] = 1;
    }
    for (let i = 0; i < 8; i++) {
      isFunc[8][size - 1 - i] = 1;
      isFunc[size - 1 - i][8] = 1;
    }

    // Version info areas (for V7+)
    if (ver >= 7) {
      const vbits = versionBits(ver);
      for (let i = 0; i < 18; i++) {
        const bit = ((vbits >> i) & 1) === 1;
        const a = Math.floor(i / 3);
        const b = size - 11 + (i % 3);
        setMod(a, b, bit, true);
        setMod(b, a, bit, true);
      }
    }

    // 4. Place data + ECC bits with Mask 0 ((r + c) % 2 === 0)
    let bitPtr = 0;
    const totalBits = allCW.length * 8;
    for (let col = size - 1; col >= 1; col -= 2) {
      if (col === 6) col--;
      const upward = ((size - 1 - col) >> 1) % 2 === 0;
      for (let step = 0; step < size; step++) {
        const r = upward ? (size - 1 - step) : step;
        for (let dc = 0; dc < 2; dc++) {
          const c = col - dc;
          if (!isFunc[r][c]) {
            let bit = 0;
            if (bitPtr < totalBits) {
              bit = (allCW[bitPtr >> 3] >> (7 - (bitPtr & 7))) & 1;
              bitPtr++;
            }
            if ((r + c) % 2 === 0) bit ^= 1;
            mat[r][c] = bit ? 1 : -1;
          }
        }
      }
    }

    // 5. Write Format Info (EC Level L = 01, Mask = 000)
    const fmt = formatBits(0b01, 0b000);
    for (let i = 0; i <= 5; i++) setMod(8, i, ((fmt >> (14 - i)) & 1) === 1, true);
    setMod(8, 7, ((fmt >> 8) & 1) === 1, true);
    setMod(8, 8, ((fmt >> 7) & 1) === 1, true);
    setMod(7, 8, ((fmt >> 6) & 1) === 1, true);
    for (let i = 0; i <= 5; i++) setMod(5 - i, 8, ((fmt >> (5 - i)) & 1) === 1, true);
    for (let i = 0; i < 8; i++) setMod(8, size - 1 - i, ((fmt >> i) & 1) === 1, true);
    for (let i = 0; i < 7; i++) setMod(size - 1 - i, 8, ((fmt >> (14 - i)) & 1) === 1, true);

    // 6. Render crisp SVG
    const q = 4;
    const full = size + q * 2;
    let rects = '';
    for (let r = 0; r < size; r++) {
      for (let c = 0; c < size; c++) {
        if (mat[r][c] === 1) {
          rects += `<rect x="${c + q}" y="${r + q}" width="1" height="1" fill="#0f172a"/>`;
        }
      }
    }
    return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${full} ${full}" width="${px}" height="${px}" shape-rendering="crispEdges"><rect width="${full}" height="${full}" fill="#ffffff"/>${rects}</svg>`;
  }

  window.DAUIQR = { generateSVG };
})();
