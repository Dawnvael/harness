const $ = id => document.getElementById(id);
const svgNS = 'http://www.w3.org/2000/svg';
const newBrowse = () => ({query: '', project: '', status: '', folded: new Set(), scroll: 0, link: ''});
const state = {token: '', global: false, route: {}, epoch: 0, graph: null, node: null, decision: null, list: null,
  directory: null, projectLabel: null, browse: newBrowse(), outline: false, search: '', positions: new Map()};
const roles = {owner: 'Owner', planner: 'Planner', checker: 'Checker', worker: 'Worker'};
const ledger = {open: 'Open', closed: 'Closed', in_progress: 'In progress', blocked: 'Blocked', deferred: 'Deferred', tombstone: 'Deleted'};
const acceptance = {pending: 'Pending acceptance', accepted: 'Accepted', hypothesis_deferred: 'Hypothesis recorded; verification pending', rejected: 'Attempt rejected', unknown: 'Acceptance unknown'};
const integration = {not_recorded: 'Integration not recorded', merged_to_parent: 'Merged into parent', delivered_to_epic: 'Delivered to Epic', not_applicable: 'No separate merge', unknown: 'Integration unknown'};
const runtime = {live: 'Session online', not_live: 'Recorded session offline', taken: 'Taken by the owner', unassigned: 'No session assigned', unknown: 'Session status unknown'};
const report = {present: 'Current report available', absent: 'No report text attached', disabled: 'Report text registered; excerpts disabled', unknown: 'Report availability unknown'};
const material = {'current-report': 'Current report', 'proof-log': 'Verification log'};

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}
function svg(tag, attrs = {}) {
  const node = document.createElementNS(svgNS, tag);
  for (const [name, value] of Object.entries(attrs)) node.setAttribute(name, value);
  return node;
}
function link(text, target, cls) {
  const a = el('a', cls, text);
  a.href = hash(target);
  return a;
}
function hash(route) {
  const params = new URLSearchParams(Object.entries(route).filter(([, v]) => v));
  return '#' + params;
}
function route() {
  const p = new URLSearchParams(location.hash.slice(1));
  return {project: state.global ? p.get('project') : null, need: p.get('need'), scope: p.get('scope'), node: p.get('node'), decision: p.get('decision')};
}
function button(text, cls, action) {
  const b = el('button', cls, text);
  b.type = 'button';
  b.addEventListener('click', action);
  return b;
}
function addPairs(dl, pairs) {
  for (const [name, value] of pairs) if (value) {
    dl.append(el('dt', '', name));
    const dd = el('dd');
    dd.append(value);
    dl.append(dd);
  }
}
function note(text) { return el('p', 'subtle note', text); }
function empty(text) { return el('p', 'notice', text); }
function badge(icon, text) {
  const out = el('span', 'badge');
  const mark = el('span', 'mark', icon);
  mark.setAttribute('aria-hidden', 'true');
  out.append(mark, document.createTextNode(text));
  return out;
}
function show(id, text) {
  $(id).hidden = !text;
  $(id).textContent = text || '';
}
function labels(meta) {
  const names = {beads: 'Work ledger', beads_decisions: 'Decisions', beads_structure: 'Task structure', beads_relations: 'Dependencies', materials: 'Node materials', runtime_mapping: 'Session mapping', hc: 'Runtime'};
  return Object.entries(meta?.sources || {}).filter(([, s]) => s.state !== 'fresh').map(([name, s]) => `${names[name] || name}${s.state === 'stale' ? ' (stale)' : ' (unavailable)'}`).join('; ');
}

async function api(path) {
  const res = await fetch('/api/v1' + path, {headers: {Authorization: `Bearer ${state.token}`}, cache: 'no-store'});
  if (res.ok) return res.json();
  const err = new Error(({400: 'The resource ID in this link is invalid.', 401: 'The access token is invalid.', 404: 'This project or work record was not found.', 503: 'Data is temporarily unavailable. Check Beads or try refreshing later.'})[res.status] || 'The request could not be completed.');
  err.code = res.status;
  throw err;
}
const projectPath = key => '/projects/' + encodeURIComponent(key);
const needPath = (id, project) => (project ? projectPath(project) : '') + '/needs/' + encodeURIComponent(id);
const nodePath = (id, node, project) => needPath(id, project) + '/nodes/' + encodeURIComponent(node);
const decisionPath = (id, key, project) => needPath(id, project) + '/decisions/' + encodeURIComponent(key);

function unlockUI(unlocked) {
  $('login').hidden = unlocked;
  $('view').hidden = !unlocked;
  $('lock').hidden = !unlocked;
  $('refresh').hidden = !unlocked;
}
function lock(message) {
  state.epoch++;
  state.token = '';
  state.list = state.graph = state.node = state.decision = state.directory = state.projectLabel = null;
  state.route = {};
  state.browse = newBrowse();
  state.search = '';
  state.positions.clear();
  $('view').replaceChildren();
  unlockUI(false);
  show('notice', '');
  show('login-error', message);
  $('token').focus();
}
$('unlock').addEventListener('submit', async event => {
  event.preventDefault();
  const token = $('token').value.trim();
  $('token').value = '';
  state.token = token;
  const epoch = ++state.epoch;
  show('login-error', '');
  try {
    // Unlock independently of any project reads, including for deep links.
    const session = await api('/session');
    if (epoch !== state.epoch) return;
    state.global = session.global;
    if (state.global) history.scrollRestoration = 'manual';
    $('home-label').textContent = state.global ? 'Work directory' : 'Work map';
    $('home-link').setAttribute('aria-label', state.global ? 'hv Work directory, all work' : 'hv Work map, project overview');
  } catch (err) {
    if (epoch !== state.epoch) return;
    return lock(err.code ? err.message : 'Could not connect to the local observer.');
  }
  unlockUI(true);
  await navigate();
});
$('lock').addEventListener('click', () => lock(''));
$('refresh').addEventListener('click', () => refresh(true));
window.addEventListener('hashchange', navigate);
window.setInterval(() => {
  if (!document.hidden && (!state.global || state.route.need)) refresh(false);
}, 5000);

async function navigate() {
  if (!state.token || $('view').hidden) return;
  const previous = state.route;
  const r = route();
  const returning = state.global && previous.need && !r.need;
  if (state.global && !previous.need && r.need && state.directory) {
    state.browse.scroll = window.scrollY;
    state.browse.link = hash({project: r.project, need: r.need});
  }
  // Save positions before swapping routes so identical IDs from different
  // projects never reuse the other project's graph or scroll state.
  rememberDiagram();
  state.route = r;
  const epoch = ++state.epoch;
  state.node = state.decision = null;
  if (previous.project !== r.project || previous.need !== r.need) state.graph = null;
  show('notice', '');
  if (!r.need && returning && state.directory) {
    render(false);
    const previousLink = Array.from($('view').querySelectorAll('.catalog-epic')).find(a => a.getAttribute('href') === state.browse.link);
    previousLink?.focus({preventScroll: true});
    window.scrollTo(0, state.browse.scroll);
    return;
  }
  const available = r.need ? state.graph : state.global ? state.directory : state.list;
  if (available) render(false);
  else $('view').replaceChildren(note(r.need ? 'Loading work map…' : 'Loading work directory…'));
  if (state.global && r.need && (previous.project !== r.project || previous.need !== r.need)) window.scrollTo(0, 0);
  await refresh(true, epoch, true);
}

async function refresh(force, epoch = state.epoch, navigation = false) {
  if (!state.token || $('view').hidden || state.pending === epoch) return;
  state.pending = epoch;
  const r = state.route;
  try {
    let changed = false;
    let errors = [];
    const requests = [];
    if (!r.need) requests.push(state.global ? ['directory', '/projects'] : ['list', '/overview']);
    else if (state.global && !r.project) errors.push('This link does not specify a project. Open the Epic from All work.');
    else {
      if (state.global && state.projectLabel?.key !== r.project && !state.directory?.projects.some(p => p.key === r.project)) requests.push(['projectLabel', projectPath(r.project)]);
      if (navigation || force || !state.graph || !r.node && !r.decision) requests.push(['graph', needPath(r.need, r.project)]);
      if (r.node) requests.push(['node', nodePath(r.need, r.node, r.project)]);
      if (r.decision) requests.push(['decision', decisionPath(r.need, r.decision, r.project)]);
    }
    const results = await Promise.allSettled(requests.map(([, path]) => api(path)));
    if (epoch !== state.epoch) return;
    for (const [i, result] of results.entries()) {
      if (result.status === 'rejected') {
        if (result.reason.code === 401) return lock(result.reason.message);
        errors.push(result.reason.code ? result.reason.message : 'Could not reach the local observer. It may have stopped.');
        continue;
      }
      const [key] = requests[i];
      if (key === 'directory' || key === 'projectLabel' || JSON.stringify(state[key]?.data) !== JSON.stringify(result.value.data)) changed = true;
      state[key] = result.value;
    }
    const statuses = r.need ? [state.graph, state.node, state.decision] : [state.list];
    for (const data of statuses) if (labels(data?.meta)) errors.push(labels(data.meta));
    show('notice', [...new Set(errors)].join('; '));
    if (changed || navigation || force) render(!navigation);
    if (navigation && (r.node && state.node || r.decision && state.decision)) {
      const heading = $('view').querySelector('.detail h2');
      if (heading) {
        heading.tabIndex = -1;
        heading.focus({preventScroll: true});
        heading.scrollIntoView({block: 'nearest'});
      }
    } else if (navigation && state.global && r.need && state.graph && !r.node && !r.decision) {
      const heading = $('view').querySelector('h1');
      heading.tabIndex = -1;
      heading.focus({preventScroll: true});
    }
  } finally {
    if (state.pending === epoch) state.pending = null;
  }
}

function rememberDiagram() {
  const old = $('view').querySelector('.diagram-frame');
  if (old) state.positions.set(old.dataset.scope, [old.scrollLeft, old.scrollTop]);
}

function render(keep) {
  const view = $('view');
  rememberDiagram();
  const active = view.contains(document.activeElement) ? document.activeElement : null;
  const focused = active?.getAttribute('href');
  const existingMaterials = view.querySelector('.evidence-list');
  const content = state.route.need ? needView() : state.global ? directoryView() : overviewView();
  if (!content) {
    const message = state.global && !state.route.need ? 'The directory could not be read. Check the local project registry, then refresh.' : 'The work map is temporarily unavailable.';
    if (state.route.need) view.replaceChildren(link(state.global ? '← All work' : '← Project overview', {}), note(message));
    else view.replaceChildren(note(message));
    return;
  }
  const newMaterials = content.querySelector('.evidence-list');
  if (keep && existingMaterials && newMaterials && existingMaterials.dataset.key === newMaterials.dataset.key) newMaterials.replaceWith(existingMaterials);
  view.replaceChildren(content);
  const next = view.querySelector('.diagram-frame');
  if (next && state.positions.has(next.dataset.scope)) next.scrollTo(...state.positions.get(next.dataset.scope));
  if (keep && focused) Array.from(view.querySelectorAll('a')).find(a => a.getAttribute('href') === focused)?.focus({preventScroll: true});
}

function overviewView() {
  if (!state.list) return null;
  const page = el('div');
  const {project, needs} = state.list.data;
  const hero = el('section', 'hero');
  const copy = el('div', 'hero-copy');
  copy.append(el('p', 'overline', `Project overview / ${project.id}`), el('h1', '', project.name), note('Open an Epic to follow its implementation, tasks, and evidence.'));
  const contours = svg('svg', {class: 'contours', viewBox: '0 0 360 235', 'aria-hidden': 'true'});
  for (const radius of [27, 46, 71, 100]) contours.append(svg('circle', {cx: 190, cy: 117, r: radius, fill: 'none', stroke: 'currentColor', opacity: '.55', 'stroke-width': 1}));
  contours.append(svg('path', {d: 'M35 117h310M190 8v219M119 46l142 142', stroke: 'currentColor', 'stroke-width': 1, opacity: '.4'}));
  contours.append(svg('circle', {cx: 190, cy: 117, r: 5, fill: 'currentColor'}));
  const annotation = svg('text', {x: 217, y: 108, class: 'contour-label'});
  annotation.textContent = 'PROJECT / ORIGIN';
  contours.append(annotation);
  hero.append(copy, contours);
  const section = el('section', 'section');
  const controls = el('div', 'overview-controls');
  const filter = el('input');
  filter.type = 'search';
  filter.placeholder = 'Find Epics by name or ID';
  filter.setAttribute('aria-label', 'Find Epics');
  filter.value = state.search;
  controls.append(el('h2', '', 'Active Epics'), filter);
  const items = el('ul', 'regions');
  const nothing = empty('');
  function filterNeeds() {
    const term = filter.value.trim().toLowerCase();
    state.search = filter.value;
    const shown = needs.filter(n => [n.id, n.title, n.need_line].some(v => v?.toLowerCase().includes(term)));
    items.replaceChildren(...shown.map(n => {
      const li = el('li');
      const region = link('', {need: n.id}, 'region');
      region.append(el('span', 'mono record-key', n.id), el('h3', '', n.title));
      if (n.need_line) region.append(note(n.need_line));
      const waits = n.waiting_decision_ids;
      const ready = n.acceptance === 'accepted';
      region.append(badge(waits?.length ? '!' : ready ? '✓' : '•', waits?.length ? `Pending human decisions: ${waits.length}` : ready ? 'Root accepted' : ledger[n.ledger_status] || n.ledger_status));
      li.append(region);
      return li;
    }));
    nothing.hidden = shown.length !== 0;
    nothing.textContent = needs.length ? 'No matching Epics.' : 'No open Epics. Create one through the hv workflow, then refresh.';
  }
  filter.addEventListener('input', filterNeeds);
  filterNeeds();
  section.append(controls, items, nothing);
  page.append(hero, section);
  return page;
}

function projectDisplayName(project, projects) {
  return projects.some(p => p.key !== project.key && p.name === project.name)
    ? `${project.name} · ${project.key.slice(0, 8)}` : project.name;
}

function directoryView() {
  if (!state.directory) return null;
  const {projects} = state.directory;
  const browse = state.browse;
  const page = el('section', 'catalog');
  const masthead = el('header', 'catalog-masthead');
  const heading = el('div');
  heading.append(el('p', 'overline', 'Project index / Work directory'), el('h1', '', 'All work'),
    el('p', 'catalog-intro', 'Browse Epics across your registered projects. Open any Epic to explore its work map.'));
  const caption = el('p', 'catalog-edition', `${projects.length} ${projects.length === 1 ? 'registered project' : 'registered projects'}`);
  masthead.append(heading, caption);
  page.append(masthead);
  if (projects.length === 0) {
    const message = el('div', 'catalog-empty');
    const help = el('p', 'subtle', 'The directory shows only registered hv projects. In an initialized project, register it with ');
    help.append(el('code', '', 'hv project add'), document.createTextNode(' and refresh this page.'));
    message.append(el('h2', '', 'No projects registered'), help);
    page.append(message);
    return page;
  }

  const controls = el('div', 'catalog-controls');
  function field(id, text, control) {
    const wrapper = el('div', 'catalog-field');
    const label = el('label', '', text);
    label.htmlFor = control.id = id;
    wrapper.append(label, control);
    controls.append(wrapper);
  }
  function option(select, value, title) {
    const item = el('option', '', title);
    item.value = value;
    select.append(item);
  }
  const search = el('input');
  search.type = 'search';
  search.placeholder = 'Title, ID, requirement, or project';
  search.value = browse.query;
  field('catalog-search', 'Find work', search);

  const projectFilter = el('select');
  option(projectFilter, '', 'All projects');
  for (const p of projects) option(projectFilter, p.key, projectDisplayName(p, projects));
  if (!projects.some(p => p.key === browse.project)) browse.project = '';
  projectFilter.value = browse.project;
  field('catalog-project', 'Project', projectFilter);

  const statusFilter = el('select');
  option(statusFilter, '', 'All statuses');
  const statuses = new Set(projects.flatMap(p => p.epics.map(e => e.status)).filter(Boolean));
  if (browse.status) statuses.add(browse.status);
  for (const s of Array.from(statuses).sort()) option(statusFilter, s, ledger[s] || s);
  statusFilter.value = browse.status;
  field('catalog-status', 'Ledger status', statusFilter);

  const reset = button('Clear filters', 'quiet catalog-clear', () => {
    search.value = projectFilter.value = statusFilter.value = '';
    update();
    search.focus();
  });
  controls.append(reset);
  const count = el('p', 'catalog-count');
  count.setAttribute('aria-live', 'polite');
  const shelves = el('div', 'catalog-shelves');
  page.append(controls, count, shelves);

  function update() {
    browse.query = search.value;
    browse.project = projectFilter.value;
    browse.status = statusFilter.value;
    const term = browse.query.trim().toLowerCase();
    const hasFilter = !!(term || browse.project || browse.status);
    reset.disabled = !hasFilter;
    const groups = document.createDocumentFragment();
    let total = 0;
    let sources = 0;
    let unavailable = 0;
    for (const p of projects) {
      if (browse.project && p.key !== browse.project) continue;
      const down = p.state === 'unavailable';
      if (down) unavailable++;
      const epics = p.epics.filter(e => (!browse.status || e.status === browse.status) && (!term ||
        [p.name, e.id, e.title, e.requirement].some(value => value?.toLowerCase().includes(term))));
      if (!down && !epics.length && !browse.project && (term || browse.status)) continue;
      sources++;
      total += epics.length;
      const group = el('details', 'catalog-project');
      let expanded = !browse.folded.has(p.key);
      group.open = expanded;
      group.addEventListener('toggle', () => {
        if (group.open === expanded) return;
        expanded = group.open;
        if (expanded) browse.folded.delete(p.key);
        else browse.folded.add(p.key);
      });
      const head = el('summary', 'catalog-project-label');
      head.append(el('span', 'catalog-project-name', projectDisplayName(p, projects)), el('span', 'catalog-project-type', p.mode === 'workspace' ? 'Workspace' : 'Repository'),
        el('span', 'catalog-project-count', down ? 'Unavailable' : `${epics.length} ${epics.length === 1 ? 'Epic' : 'Epics'}`));
      group.append(head);
      if (down) group.append(el('p', 'catalog-source-note', 'This project or its ledger could not be read. Its work is not included in the count.'));
      else {
        if (p.state === 'stale') group.append(el('p', 'catalog-source-note', 'Showing the last available result. This project may have changed.'));
        if (!epics.length) group.append(el('p', 'catalog-source-note', term || browse.status ? 'No Epics match these filters.' : 'No Epics recorded.'));
        const rows = el('ul', 'catalog-rows');
        for (const e of epics) {
          const row = el('li');
          const a = link('', {project: p.key, need: e.id}, 'catalog-epic');
          const copy = el('span', 'catalog-epic-text');
          copy.append(el('strong', '', e.title || e.id));
          if (e.requirement) copy.append(el('span', '', e.requirement));
          a.append(el('span', 'catalog-epic-id', e.id), copy, el('span', 'catalog-epic-status', ledger[e.status] || e.status || 'Unknown'));
          row.append(a);
          rows.append(row);
        }
        if (rows.childElementCount) group.append(rows);
      }
      groups.append(group);
    }
    if (!sources) groups.append(el('p', 'catalog-empty', 'No Epics match these filters.'));
    count.textContent = `${total} ${hasFilter ? 'matching ' : ''}${total === 1 ? 'Epic' : 'Epics'}${unavailable ? ` · ${unavailable} ${unavailable === 1 ? 'project' : 'projects'} unavailable` : ''}`;
    shelves.replaceChildren(groups);
  }
  search.addEventListener('input', update);
  projectFilter.addEventListener('change', update);
  statusFilter.addEventListener('change', update);
  update();
  return page;
}

function needView() {
  if (!state.graph) return null;
  const graph = state.graph.data;
  const r = state.route;
  const nodes = new Map(graph.nodes.map(n => [n.id, n]));
  const children = new Map();
  for (const n of graph.nodes) if (n.parent_id) children.set(n.parent_id, [...children.get(n.parent_id) || [], n]);
  const decisions = new Map(graph.decisions.map(d => [d.id, d]));
  const base = {project: r.project, need: r.need};
  const scope = nodes.get(r.scope) || nodes.get(nodes.get(r.node)?.parent_id) || nodes.get(r.need);
  const scopeID = scope?.id || r.need;
  const outer = el('div');
  const crumbs = el('nav', 'breadcrumb');
  crumbs.setAttribute('aria-label', 'Breadcrumbs');
  crumbs.append(link(state.global ? 'All work' : 'Project overview', {}), document.createTextNode('/'));
  if (state.global) {
    const project = state.directory?.projects.find(p => p.key === r.project) || state.projectLabel;
    if (project?.key === r.project) crumbs.append(el('span', '', project.name), document.createTextNode('/'));
  }
  crumbs.append(link(graph.need.title, base));
  const parents = [];
  for (let p = scope; p && p.id !== r.need && !parents.some(n => n.id === p.id); p = nodes.get(p.parent_id)) parents.unshift(p);
  for (const p of parents) crumbs.append(document.createTextNode('/'), link(p.title, {...base, scope: p.id}));
  outer.append(crumbs, el('p', 'overline', `Implementation route / ${scopeID}`), el('h1', '', scope?.id === r.need ? graph.need.title : scope?.title || graph.need.title));
  const frame = el('dl', 'frame');
  for (const [label, value] of [['Requirement statement', graph.need.need_line], ['Data statement', graph.need.data_line]]) {
    const box = el('div');
    addPairs(box, [[label, value || 'Not recorded']]);
    frame.append(box);
  }
  outer.append(frame);
  if (!graph.need.frozen) outer.append(note('The frame is not frozen yet.'));
  if (!graph.structure_complete || !graph.relations_complete) outer.append(empty('The work map loaded only part of the structure or relationships. A missing line does not imply no dependency.'));
  const section = el('section', 'section');
  const controls = el('div', 'section-head');
  const switcher = el('div', 'controls');
  for (const [name, outline] of [['Route map', false], ['Outline', true]]) {
    const b = button(name, 'toggle', () => { state.outline = outline; render(true); });
    b.setAttribute('aria-pressed', String(state.outline === outline));
    switcher.append(b);
  }
  controls.append(el('h2', '', 'Work at this level'), switcher);
  section.append(controls);
  const visible = children.get(scopeID) || [];
  const edges = graph.relations.filter(e => e.from.kind === 'node' && e.to.kind === 'node');
  const nav = n => ({...base, scope: children.has(n.id) ? n.id : scopeID === r.need ? '' : scopeID, node: children.has(n.id) ? '' : n.id});
  const detailLink = n => link(n.title, {...base, scope: scopeID === r.need ? '' : scopeID, node: n.id});
  const status = n => nodeStatus(n, graph, nodes, children);
  if (visible.length === 0) section.append(empty(graph.structure_complete ? 'No child steps are recorded at this level.' : 'Child steps at this level could not be loaded.'));
  else if (state.outline) section.append(outlineView(visible, nav, detailLink, status, graph.relations, nodes, decisions, base));
  else section.append(diagramView(visible, nav, status, edges, r.node, scopeID));
  section.append(link(scopeID === r.need ? 'View the Epic root' : 'View this slice', {...base, scope: scopeID === r.need ? '' : scopeID, node: scopeID}));
  outer.append(section);
  const pending = graph.decisions.filter(d => d.ledger_status !== 'closed');
  if (pending.length) {
    const s = el('section', 'section');
    s.append(el('h2', '', 'Pending human decision'));
    const ul = el('ul');
    for (const d of pending) {
      const li = el('li');
      li.append(link(d.title, {...base, scope: scopeID, decision: d.id}));
      ul.append(li);
    }
    s.append(ul);
    outer.append(s);
  }
  if (r.node) outer.append(nodeView(state.node?.data, nodes, decisions, base));
  if (r.decision) outer.append(decisionView(state.decision?.data, nodes, base));
  return outer;
}

function nodeStatus(n, graph, nodes, children) {
  if (n.disposition === 'burned') return ['×', 'Discarded'];
  if (n.disposition === 'exhausted') return ['×', 'Attempts exhausted'];
  const blockers = graph.relations.filter(e => e.type === 'requires' && e.gate === 'waiting' && e.from.id === n.id);
  if (blockers.some(e => e.to.kind === 'decision')) return ['!', 'Waiting for a human decision'];
  if (blockers.length) return ['!', 'Waiting for prerequisites'];
  if (n.frame_stale) return ['!', 'Based on an outdated frame'];
  if (n.integration === 'merged_to_parent') return ['✓', 'Merged into parent'];
  if (n.integration === 'delivered_to_epic') return ['✓', 'Delivered to Epic'];
  if (n.acceptance === 'accepted') {
    if (graph.relations.some(e => e.type === 'reviews' && e.to.id === n.id && nodes.has(e.from.id) && (nodes.get(e.from.id).ledger_status !== 'closed' || nodes.get(e.from.id).disposition === 'burned'))) return ['!', 'Accepted; review pending'];
    return ['✓', n.integration === 'not_recorded' ? 'Accepted; integration not recorded' : 'Accepted'];
  }
  if (n.acceptance === 'hypothesis_deferred') return ['?', 'Hypothesis pending verification'];
  if (children.get(n.id)?.some(c => graph.relations.some(e => e.type === 'requires' && e.gate === 'waiting' && e.from.id === c.id && e.to.kind === 'decision'))) return ['!', 'A child step needs a human decision'];
  return ['•', ledger[n.ledger_status] || 'Status unknown'];
}

// Layout ranks only real same-level prerequisite edges. Reviews are overlaid
// as dashed lines and never become extra scheduling constraints.
function diagramView(visible, nav, status, edges, selected, scopeID) {
  const section = el('div');
  const legend = el('ul', 'legend');
  for (const [cls, text] of [['line-key', 'Prerequisite → dependent (shown even after release)'], ['line-key review', 'Review → review target']]) {
    const li = el('li');
    li.append(el('span', cls), document.createTextNode(text));
    legend.append(li);
  }
  section.append(legend);
  const ids = new Set(visible.map(n => n.id));
  const inside = edges.filter(e => ids.has(e.from.id) && ids.has(e.to.id));
  const pending = new Map(visible.map(n => [n.id, 0]));
  const consumers = new Map(visible.map(n => [n.id, []]));
  for (const edge of inside) if (edge.type === 'requires') {
    pending.set(edge.from.id, 1 + pending.get(edge.from.id));
    consumers.get(edge.to.id).push(edge.from.id);
  }
  const queue = visible.filter(n => pending.get(n.id) === 0).map(n => n.id);
  const rank = new Map();
  const furthest = new Map();
  for (let i = 0; i < queue.length; i++) {
    const id = queue[i];
    const lane = furthest.get(id) || 0;
    rank.set(id, lane);
    for (const next of consumers.get(id)) {
      furthest.set(next, Math.max(furthest.get(next) || 0, 1 + lane));
      pending.set(next, pending.get(next) - 1);
      if (pending.get(next) === 0) queue.push(next);
    }
  }
  const fallback = Math.max(0, ...rank.values()) + 1;
  if (rank.size !== visible.length) section.append(empty('Some dependencies form a cycle; their order cannot be determined. The outline retains the original relationships.'));
  const used = new Map();
  const points = new Map();
  for (const n of visible) {
    const lane = rank.get(n.id) ?? fallback;
    const row = used.get(lane) || 0;
    used.set(lane, row + 1);
    points.set(n.id, {x: 20 + lane * 270, y: 22 + row * 144});
  }
  const width = Math.max(...Array.from(points.values(), p => p.x)) + 230;
  const height = Math.max(...Array.from(points.values(), p => p.y)) + 144;
  const frame = el('div', 'diagram-frame');
  frame.tabIndex = 0;
  frame.dataset.scope = JSON.stringify([state.route.project, state.route.need, scopeID]);
  frame.setAttribute('role', 'region');
  frame.setAttribute('aria-label', 'Scrollable implementation map. Switch to the outline for all relationships.');
  const map = el('div', 'diagram');
  map.style.width = `${width}px`;
  map.style.height = `${height}px`;
  const lines = svg('svg', {width, height, 'aria-hidden': 'true'});
  const defs = svg('defs');
  for (const [id, color] of [['prerequisite', 'var(--accent)'], ['reviewer', 'var(--muted)']]) {
    const marker = svg('marker', {id, viewBox: '0 0 8 8', refX: 7, refY: 4, markerWidth: 5, markerHeight: 5, orient: 'auto-start-reverse'});
    marker.append(svg('path', {d: 'M0 0L8 4L0 8Z', fill: color}));
    defs.append(marker);
  }
  lines.append(defs);
  const rendered = [];
  for (const edge of inside) {
    const review = edge.type === 'reviews';
    const a = points.get(review ? edge.from.id : edge.to.id);
    const b = points.get(review ? edge.to.id : edge.from.id);
    let path;
    if (review) {
      path = `M${a.x + 115},${a.y} C${a.x + 110},${a.y - 21} ${b.x + 110},${b.y - 21} ${b.x + 115},${b.y}`;
    } else {
      const turn = (a.x + 206 + b.x) / 2;
      path = `M${a.x + 206},${a.y + 62} C${turn},${a.y + 62} ${turn},${b.y + 62} ${b.x},${b.y + 62}`;
    }
    const line = svg('path', {class: review ? 'edge review' : 'edge', d: path, 'marker-end': `url(#${review ? 'reviewer' : 'prerequisite'})`});
    const t = svg('title');
    t.textContent = review ? `Reviews ${edge.to.id}` : `Depends on ${edge.to.id} · ${{waiting: 'Blocked', clear: 'Clear', unknown: 'Unknown'}[edge.gate]}`;
    line.append(t);
    lines.append(line);
    rendered.push([edge, line]);
  }
  map.append(lines);
  const emphasize = id => rendered.forEach(([edge, line]) => line.classList.toggle('is-muted', Boolean(id && id !== edge.from.id && id !== edge.to.id)));
  for (const n of visible) {
    const {x, y} = points.get(n.id);
    const station = el('article', `station${selected === n.id ? ' selected' : ''}`);
    station.style.left = `${x}px`;
    station.style.top = `${y}px`;
    const target = nav(n);
    const title = link(n.title + (target.node ? '' : ' ↗'), target);
    const [mark, text] = status(n);
    title.title = `${n.title} · ${text}`;
    title.setAttribute('aria-label', `${n.title}, ${text}${target.node ? ', view work' : ', open slice'}`);
    station.append(title, badge(mark, text), el('span', 'mono record-key', `${roles[n.role] || n.role || 'Node'} / ${n.id}`));
    station.addEventListener('pointerenter', () => emphasize(n.id));
    station.addEventListener('pointerleave', () => emphasize(selected));
    title.addEventListener('focus', () => emphasize(n.id));
    title.addEventListener('blur', () => emphasize(selected));
    map.append(station);
  }
  frame.append(map);
  section.append(frame);
  return section;
}

function refLink(ref, nodes, decisions, base) {
  if ((ref.kind === 'node' || ref.kind === 'reference') && nodes.has(ref.id)) return link(nodes.get(ref.id).title, {...base, node: ref.id});
  if ((ref.kind === 'decision' || ref.kind === 'reference') && decisions.has(ref.id)) return link(decisions.get(ref.id).title, {...base, decision: ref.id});
  return el('span', 'mono', `${ref.id} (external or not loaded)`);
}
function relationRows(id, relations, nodes, decisions, base) {
  const out = el('ul');
  for (const e of relations) {
    if (e.from.id !== id && e.to.id !== id) continue;
    const outgoing = e.from.id === id;
    const li = el('li');
    const title = e.type === 'requires' ? (outgoing ? 'Prerequisite: ' : 'Dependent: ') : e.type === 'reviews' ? (outgoing ? 'Reviews: ' : 'Reviewer: ') : 'Related decision: ';
    li.append(document.createTextNode(title), refLink(outgoing ? e.to : e.from, nodes, decisions, base));
    if (e.type === 'requires') li.append(document.createTextNode(` (${{waiting: 'Blocked', clear: 'Clear', unknown: 'Status unknown'}[e.gate] || 'Status unknown'})`));
    out.append(li);
  }
  return out.childElementCount ? out : note('No related edges were found.');
}
function outlineView(visible, nav, detailLink, status, relations, nodes, decisions, base) {
  const wrap = el('div', 'table-wrap');
  const table = el('table');
  const head = el('thead');
  const hdr = el('tr');
  for (const title of ['Work', 'Current status', 'Recorded relationships']) {
    const th = el('th', '', title);
    th.scope = 'col';
    hdr.append(th);
  }
  head.append(hdr);
  const body = el('tbody');
  for (const n of visible) {
    const row = el('tr');
    const entry = el('td');
    const target = nav(n);
    entry.append(target.node ? detailLink(n) : link(n.title + ' ↗', target), el('div', 'mono record-key', n.id));
    const phase = el('td');
    phase.append(badge(...status(n)));
    const rel = el('td');
    rel.append(relationRows(n.id, relations, nodes, decisions, base));
    row.append(entry, phase, rel);
    body.append(row);
  }
  table.append(head, body);
  wrap.append(table);
  return wrap;
}

function nodeView(detail, nodes, decisions, base) {
  const section = el('section', 'section detail');
  if (!detail) {
    section.append(el('h2', '', 'Work details'), note('Node details have not loaded yet.'));
    return section;
  }
  const n = detail.node;
  section.append(el('p', 'overline', `Work details / ${n.id}`), el('h2', '', n.title));
  const grid = el('div', 'detail-grid');
  const task = el('div', 'sheet');
  task.append(el('h3', '', 'Scope and relationships'), note(detail.description || 'The ledger has no further description of this work.'));
  const incoming = state.graph?.data.relations.filter(e => e.to.id === n.id && e.from.id !== n.id) || [];
  const source = [...detail.relations.filter(e => e.from.id === n.id), ...incoming];
  task.append(relationRows(n.id, source, nodes, decisions, base));
  if (detail.expected_proof) {
    const dl = el('dl');
    addPairs(dl, [['Expected proof', detail.expected_proof]]);
    task.append(dl);
  }
  const status = el('div', 'sheet');
  const dl = el('dl');
  addPairs(dl, [
    ['Ledger', ledger[n.ledger_status] || n.ledger_status],
    ['Repository', n.repository], ['Acceptance', acceptance[n.acceptance]], ['Integration', integration[n.integration]],
    ['Session', runtime[detail.runtime.state]],
    ['Current submission', detail.report.attempt_number ? `Attempt ${detail.report.attempt_number} · ${detail.report.submission_state === 'submitted' ? 'Submitted' : 'Not submitted'}` : null],
    ['Dispatch frame', n.frame_stale ? 'Outdated; recheck required' : null],
    ['Verified commit', detail.report.verification?.commit],
    ['Report text', report[detail.report.availability]],
    ['Assignee', detail.taken_by ? refLink({kind: 'node', id: detail.taken_by}, nodes, decisions, base) : roles[n.role]],
    ['Actual persona', detail.runtime.persona], ['Planned persona', n.persona],
    ['Session started', detail.runtime.started_at ? new Date(detail.runtime.started_at).toLocaleString() : null],
    ['Failures', n.fail_count ? String(n.fail_count) : null],
  ]);
  status.append(el('h3', '', 'Ledger and runtime'), dl);
  grid.append(task, status);
  section.append(grid);
  const evidence = el('div', 'evidence-list sheet section');
  evidence.dataset.key = JSON.stringify([base.project, base.need, n.id, detail.evidence, detail.evidence_complete]);
  evidence.append(el('h3', '', 'Evidence'), note('The current report is the agent claim. hv records acceptance. The combined log is still scoped to the node.'));
  if (!detail.evidence_complete) evidence.append(empty('Some materials could not be read.'));
  if (!detail.evidence.length) evidence.append(note('No report or proof materials are available to display.'));
  for (const ref of detail.evidence) {
    const item = el('details', 'evidence');
    const summary = el('summary', '', material[ref.key] || `Archived report ${ref.key.split('-').at(-1)}`);
    const slot = el('div');
    item.append(summary, slot);
    let reading = false;
    item.addEventListener('toggle', async () => {
      if (!item.open || reading) return;
      reading = true;
      slot.replaceChildren(note('Loading…'));
      try {
        const {data, meta} = await api(nodePath(base.need, n.id, base.project) + '/evidence/' + encodeURIComponent(ref.key));
        if (ref.attempt_id && data.attempt_id !== ref.attempt_id) {
          slot.replaceChildren(note('The attempt changed. Refresh to see the current one.'));
          return;
        }
        const dl = el('dl');
        if (data.report) addPairs(dl, [['Reported verdict', data.report.verdict], ['Proof type', data.report.proof_kind], ['Frame change', data.report.meaning]]);
        slot.replaceChildren(dl);
        if (labels(meta)) slot.append(empty(labels(meta)));
        if (data.excerpt.state === 'disabled') slot.append(note('Material excerpts are disabled. Start with --show-evidence-text to enable bounded excerpts.'));
        if (data.excerpt.state === 'absent') slot.append(note('No report text was attached to this attempt.'));
        if (data.excerpt.state === 'unavailable') slot.append(note('The text is temporarily unavailable.'));
        if (data.excerpt.state === 'available') {
          slot.append(el('pre', 'evidence-output', data.excerpt.text || '(no text)'));
          if (data.excerpt.truncated) slot.append(note('This is a limited excerpt, not the full text.'));
        }
      } catch (err) {
        if (err.code === 401) return lock(err.message);
        slot.replaceChildren(empty(err.message));
      } finally { reading = false; }
    });
    evidence.append(item);
  }
  section.append(evidence);
  return section;
}
function decisionView(d, nodes, base) {
  const section = el('section', 'section detail');
  section.append(el('p', 'overline', 'Human decision / read-only'), el('h2', '', d?.title || 'Decision details have not loaded yet'));
  if (!d) return section;
  const dl = el('dl', 'sheet');
  addPairs(dl, [
    ['Source', refLink({kind: 'node', id: d.from_node_id}, nodes, new Map(), base)],
    ['Status', d.ledger_status === 'closed' ? 'Closed' : 'Pending human decision'],
    ['Changed field', {need: 'Requirement statement', data: 'Data statement'}[d.field]], ['Previous recorded value', d.previous], ['Proposal', d.proposed],
  ]);
  section.append(dl);
  if (d.ledger_status !== 'closed') section.append(note('Answer in the original session. The work map does not submit answers.'));
  return section;
}
