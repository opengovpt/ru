'use strict';
// rud's local page: validates and summarizes Relatório Único Anexo C XML files on this computer only.
// Every string inserted into the DOM goes in as plain text, never as markup.

const $ = (id) => document.getElementById(id);
const el = (tag, text, cls) => {
  const e = document.createElement(tag);
  if (text != null) e.textContent = text;
  if (cls) e.className = cls;
  return e;
};

const SITUATIONS = {
  '01': 'Frequentou formação profissional no ano de referência',
  '02': 'Compensação monetária ou crédito de horas (art.º 132 e 134, Lei 7/2009)',
  '03': 'Trabalhador-estudante ou RVCC (n.º 4, art.º 131, Lei 7/2009)',
  '08': 'Outra situação (não frequência)',
};

// Keep headroom under rud's 12 MiB JSON app body limit for JSON string escaping (tabs/CRLF).
const MAX_XML_BYTES = 7 * 1024 * 1024;
const MAX_APP_JSON_BYTES = 12 * 1024 * 1024;
let ended = false;

function quoted(path) {
  if (/^[\w/.:-]+$/.test(path) || /^([A-Za-z]:\\|\\\\)[\w\\/.:-]+$/.test(path)) return path;
  if (/^[A-Za-z]:\\/.test(path) || path.startsWith('\\\\')) return '"' + path + '"';
  return "'" + path.replace(/'/g, "'\\''") + "'";
}

async function appPost(path, payload) {
  const raw = typeof payload === 'string' ? payload : JSON.stringify(payload);
  return fetch(path, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-Rud-App': '1',
    },
    cache: 'no-store',
    body: raw,
  });
}

async function loadState() {
  if (ended) return;
  try {
    const r = await fetch('/app/state', {cache: 'no-store'});
    if (!r.ok) throw new Error(String(r.status));
    const st = await r.json();
    $('version').textContent = 'rud ' + st.rud;
    $('desktop').textContent = JSON.stringify({mcpServers: {ru: {command: st.program, args: ['mcp']}}}, null, 2);
    $('code').textContent = 'claude mcp add ru -- ' + quoted(st.program) + ' mcp';
    $('codex').textContent = 'codex mcp add ru -- ' + quoted(st.program) + ' mcp';
    $('offline').hidden = true;
  } catch (e) {
    $('offline').hidden = false;
  }
}

function setStatus(text, kind) {
  const box = $('status');
  if (!text) {
    box.hidden = true;
    return;
  }
  box.textContent = text;
  box.className = 'notice' + (kind ? ' ' + kind : '');
  box.hidden = false;
}

function addMetric(dl, label, value) {
  const wrap = el('div', null, 'metric');
  wrap.append(el('dt', label), el('dd', String(value)));
  dl.append(wrap);
}

function renderReport(fileName, data) {
  $('filename').textContent = fileName;
  const badge = $('badge');
  if (data.valid) {
    badge.textContent = 'Válido para entrega';
    badge.className = 'badge ok';
  } else {
    const n = data.problems.length;
    badge.textContent = n === 1 ? '1 problema encontrado' : n + ' problemas encontrados';
    badge.className = 'badge bad';
  }

  const s = data.summary;
  const dl = $('metrics');
  dl.replaceChildren();
  addMetric(dl, 'Entidade', s.name ? s.name + ' (ID ' + s.entity + ')' : 'ID ' + s.entity);
  addMetric(dl, 'Ano de referência', s.year);
  addMetric(dl, 'Teve trabalhadores (I.1)', s.hadWorkers ? 'Sim' : 'Não');
  if (s.cae) addMetric(dl, 'CAE Rev.4', s.cae);
  addMetric(dl, 'Ações de formação', s.trainingActions);
  addMetric(dl, 'Horas de ação', s.totalActionHours + ' h');
  addMetric(dl, 'Trabalhadores distintos', s.distinctWorkers);
  addMetric(dl, 'Linhas de trabalhadores', s.workerRows);
  addMetric(dl, 'Registos de participação', s.attendanceRecords);
  addMetric(dl, 'Horas × participante', s.totalParticipantHours + ' h');

  const pCard = $('problems-card');
  const pBody = $('problems-body');
  pBody.replaceChildren();
  if (data.problems.length > 0) {
    $('problems-title').textContent = data.problems.length === 1
      ? '1 problema a corrigir'
      : data.problems.length + ' problemas a corrigir';
    for (const p of data.problems) {
      const tr = el('tr');
      tr.append(el('td', p.field || '—', 'mono'), el('td', p.message));
      pBody.append(tr);
    }
    pCard.hidden = false;
  } else {
    pCard.hidden = true;
  }

  const sCard = $('situations-card');
  const sBody = $('situations-body');
  sBody.replaceChildren();
  const sitCodes = Object.keys(s.bySituation || {}).sort();
  if (sitCodes.length > 0) {
    for (const code of sitCodes) {
      const tr = el('tr');
      tr.append(el('td', code, 'mono'), el('td', SITUATIONS[code] || 'Código ' + code), el('td', String(s.bySituation[code])));
      sBody.append(tr);
    }
    sCard.hidden = false;
  } else {
    sCard.hidden = true;
  }

  const aCard = $('areas-card');
  const aBody = $('areas-body');
  aBody.replaceChildren();
  if (s.byArea && s.byArea.length > 0) {
    for (const a of s.byArea) {
      const tr = el('tr');
      tr.append(
        el('td', a.code, 'mono'),
        el('td', a.name || '—'),
        el('td', String(a.actions)),
        el('td', a.actionHours + ' h'),
        el('td', String(a.distinctWorkers)),
        el('td', String(a.attendanceRecords)),
        el('td', a.participantHours + ' h'),
      );
      aBody.append(tr);
    }
    aCard.hidden = false;
  } else {
    aCard.hidden = true;
  }

  $('result').hidden = false;
}

async function handleFile(file) {
  if (!file) return;
  if (file.size > MAX_XML_BYTES) {
    $('result').hidden = true;
    setStatus('O ficheiro ultrapassa o limite de 7 MiB da página. Para ficheiros maiores, use «rud check ficheiro.xml».', 'bad');
    return;
  }
  setStatus('A verificar ' + file.name + '…', '');
  let xml;
  try {
    const raw = new Uint8Array(await file.arrayBuffer());
    xml = new TextDecoder('utf-8', {fatal: true}).decode(raw);
  } catch (e) {
    $('result').hidden = true;
    setStatus('O ficheiro não está codificado em UTF-8 válido. Converta o XML para UTF-8 antes de o verificar.', 'bad');
    return;
  }
  const encoded = JSON.stringify({xml});
  if (new Blob([encoded]).size > MAX_APP_JSON_BYTES) {
    $('result').hidden = true;
    setStatus('O ficheiro ultrapassa o limite de envio da página. Para ficheiros maiores, use «rud check ficheiro.xml».', 'bad');
    return;
  }
  try {
    const r = await appPost('/app/anexoc/inspect', encoded);
    const j = await r.json().catch(() => ({}));
    if (!r.ok) {
      $('result').hidden = true;
      setStatus(r.status === 413
        ? 'O ficheiro ultrapassa o limite da página. Use «rud check ficheiro.xml».'
        : (j.detail || 'Não foi possível ler o ficheiro XML (erro ' + r.status + ').'), 'bad');
      return;
    }
    setStatus('', '');
    renderReport(file.name, j);
    $('offline').hidden = true;
  } catch (e) {
    $('result').hidden = true;
    setStatus('O rud não respondeu.', 'bad');
    $('offline').hidden = false;
  }
}

const dropzone = $('dropzone');
const fileInput = $('file');

$('pick').addEventListener('click', (ev) => {
  ev.stopPropagation();
  fileInput.click();
});
dropzone.addEventListener('click', () => fileInput.click());
dropzone.addEventListener('dragover', (ev) => {
  ev.preventDefault();
  dropzone.classList.add('drag');
});
dropzone.addEventListener('dragleave', () => dropzone.classList.remove('drag'));
dropzone.addEventListener('drop', (ev) => {
  ev.preventDefault();
  dropzone.classList.remove('drag');
  if (ev.dataTransfer && ev.dataTransfer.files && ev.dataTransfer.files[0]) {
    handleFile(ev.dataTransfer.files[0]);
  }
});
fileInput.addEventListener('change', () => {
  if (fileInput.files && fileInput.files[0]) {
    handleFile(fileInput.files[0]);
    fileInput.value = '';
  }
});

$('niss-form').addEventListener('submit', async (ev) => {
  ev.preventDefault();
  const out = $('niss-result');
  const niss = $('niss-input').value.trim();
  if (!niss) return;
  try {
    const r = await appPost('/app/niss', {niss});
    const j = await r.json().catch(() => ({}));
    if (!r.ok) {
      out.textContent = j.detail || 'Erro ao validar o NISS (' + r.status + ').';
      out.className = 'notice bad';
    } else if (j.valid) {
      const kind = j.kind === 'worker' ? 'trabalhador / pessoa singular' : 'pessoa coletiva';
      out.textContent = 'NISS válido (' + kind + ').';
      out.className = 'notice ok';
    } else {
      out.textContent = 'NISS inválido (esperam-se 11 dígitos começados por 1 ou 2 com dígito de controlo válido).';
      out.className = 'notice bad';
    }
    out.hidden = false;
  } catch (e) {
    out.textContent = 'O rud não respondeu.';
    out.className = 'notice bad';
    out.hidden = false;
  }
});

$('quit').addEventListener('click', async () => {
  if (!confirm('Terminar o rud? Deixa de responder a esta página e à sua IA.')) return;
  try {
    const r = await appPost('/app/quit', {});
    if (r.ok) {
      ended = true;
      $('work').hidden = true;
      $('quit').hidden = true;
      $('ended').hidden = false;
    }
  } catch (e) {
    $('offline').hidden = false;
  }
});

for (const b of document.querySelectorAll('[data-copy]')) {
  b.addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText($(b.dataset.copy).textContent);
      b.textContent = 'Copiado';
      setTimeout(() => { b.textContent = 'Copiar'; }, 2000);
    } catch (e) { /* text stays selectable */ }
  });
}

loadState();
