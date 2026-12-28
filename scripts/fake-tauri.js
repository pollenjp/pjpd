// Stands in for the desktop app (window.__TAURI__) in headless tests: the commands of app/crates/pjpd-app over files that
// live in the page. go tool test puts it before the page's own scripts in the desktop suites of editor-test.js, which reach
// it as window.__desk. The answers have the shapes that the Rust tests the_page_gets_… (disk.rs, launch.rs, main.rs, send.rs)
// pin down: change both together.
(() => {
  const files = new Map(); // path -> { text, mtime, readOnly, bundled, locked (why it cannot be read), binary (not UTF-8), link (where it leads to) }
  const listeners = new Map();
  const copy = v => v === undefined ? null : JSON.parse(JSON.stringify(v)); // what crosses the bridge is JSON …
  const hasHalf = v => /\\ud[89a-f]/i.test(JSON.stringify(v).replace(/\\\\/g, '')); // … which the app cannot read with half of a character in it
  let clock = 0;

  const hashOf = text => { let h = 5381; for (let i = 0; i < text.length; i++) h = (h * 33 ^ text.charCodeAt(i)) >>> 0; return h.toString(16) + '-' + text.length; };
  const stampOf = f => ({ meta: `${f.mtime}-${f.text.length}`, hash: hashOf(f.text), ...(f.link ? { link: f.link } : {}) });
  const diagramOf = (path, f) => ({
    path, content: f.text.replace(/^\ufeff/, ''), readOnly: !!(f.readOnly || f.bundled), exampleId: null, stamp: f.bundled ? null : stampOf(f),
  });
  const read = path => {
    const f = files.get(path);
    if (!f) throw `failed to read ${path}: not found`;
    if (f.locked) throw `failed to read ${path}: ${f.locked}`;
    return diagramOf(path, f);
  };

  // Earlier versions, as versions.rs keeps them: <number>.pjpdjson after the name of the file, in .pjpd_cache next to it.
  const versionFile = (path, number) => {
    const [, dir, name] = /^(.*[\\/])?([^\\/]*)$/.exec(path);
    return `${/(^|[\\/])\.pjpd_cache[\\/]$/.test(dir || '') ? dir : (dir || '') + '.pjpd_cache/'}${name}.${number}.pjpdjson`;
  };
  const versionsOf = path => { // from new to old
    const [before, after] = versionFile(path, '*').split('*');
    return [...files.keys()].filter(f => f.startsWith(before) && f.endsWith(after)).map(f => f.slice(before.length, -after.length)).filter(n => /^[1-9]\d*$/.test(n))
      .map(Number).sort((a, b) => b - a).map(number => ({ number, time: files.get(versionFile(path, number)).kept }));
  };
  const keep = (path, text) => {
    if (desk.noVersions) throw desk.noVersions;
    const all = versionsOf(path), same = all.find(v => files.get(versionFile(path, v.number)).text === text);
    if (same && same === all[0]) return same;
    const number = all.length ? all[0].number + 1 : 1;
    files.set(versionFile(path, number), { text, mtime: ++clock, kept: Date.now() });
    if (same) files.delete(versionFile(path, same.number));
    versionsOf(path).slice(10).forEach(v => files.delete(versionFile(path, v.number)));
    return versionsOf(path)[0];
  };

  const desk = window.__desk = {
    files,
    calls: [], // [command, arguments], in order
    title: '', // the window's
    initial: null, // the path given at the start
    chosen: null, // what the file dialogs return (null: cancelled), or a promise of it
    send: null, // the send command given at the start: { label, command } (null: none)
    sendResult: { state: 'sent' }, // what sending gives
    delay: 0, // ms before a command answers
    slow: {}, // the same for single commands
    noVersions: '', // why no version can be kept
    versions: path => versionsOf(path).map(v => files.get(versionFile(path, v.number)).text), // from new to old
    write(path, text, more = {}) { files.set(path, { ...files.get(path), text, mtime: ++clock, ...more }); },
    text: path => files.has(path) ? files.get(path).text : null,
    start(path, data, more) { desk.write(path, JSON.stringify(data), more); desk.initial = path; },
    asked: cmd => desk.calls.filter(c => c[0] === cmd).map(c => c[1]),
    emit(name, payload) { (listeners.get(name) || []).forEach(fn => fn({ event: name, payload })); },
  };

  desk.commands = {
    get_initial_file() {
      if (desk.initial === null) return null;
      return { path: desk.initial, ...desk.commands.check_diagram_file({ path: desk.initial, seen: null, trustMeta: false }) };
    },
    read_diagram_file: ({ path }) => read(path),
    check_diagram_file({ path, seen, trustMeta }) {
      const f = files.get(path);
      if (!f) return { state: 'missing' };
      const stamp = stampOf(f);
      if (seen && trustMeta && seen.meta === stamp.meta) return { state: 'same', stamp: seen };
      if (f.locked) return { state: 'unreadable', error: `failed to read ${path}: ${f.locked}`, stamp: null };
      if (seen && seen.hash === stamp.hash) return { state: 'same', stamp };
      if (f.binary) return { state: 'unreadable', error: `failed to read ${path}: it is not UTF-8 text`, stamp };
      return { state: 'changed', diagram: diagramOf(path, f) };
    },
    save_diagram_file({ path, content, known, keep: first, keptHash }) {
      const f = files.get(path);
      if (f && f.bundled) throw 'bundled example files are read-only; please use Save As to save a copy';
      if (f && f.locked) throw `failed to read ${path} before saving: ${f.locked}`;
      if (f && known && known.hash !== hashOf(f.text)) return { state: 'conflict' };
      let kept = null;
      if (f && first && f.text !== content && hashOf(f.text) !== keptHash) try { kept = keep(path, f.text); } catch (e) { return { state: 'notKept', error: String(e) }; }
      desk.write(path, content, { binary: false });
      return { state: 'saved', stamp: stampOf(files.get(path)), kept };
    },
    keep_version({ path, content, newFolder }) {
      const folder = versionFile(path, 1).replace(/[^\\/]*$/, '');
      if (!newFolder && ![...files.keys()].some(f => f.startsWith(folder))) throw 'failed to write to /work/.pjpd_cache: the diagram is gone';
      return keep(path, content);
    },
    list_versions: ({ path }) => versionsOf(path),
    read_version({ path, number }) {
      const f = files.get(versionFile(path, number));
      if (!f) throw `failed to read version ${number}: not found`;
      return f.text;
    },
    open_file_dialog: async () => { const path = await desk.chosen; return path === null ? null : read(path); },
    async save_file_dialog({ open }) { const path = await desk.chosen; return open && path && open.toLowerCase() === path.toLowerCase() ? open : path; },
    list_examples: () => [],
    load_example({ id }) {
      const f = files.get(id);
      if (!f) throw `failed to load example ${id}`;
      return { path: null, content: f.text, readOnly: true, exampleId: id, stamp: null };
    },
    set_window_title({ title }) { desk.title = title; },
    get_send_target: () => desk.send,
    send_to_agent() {
      if (!desk.send) throw 'the app was started without a send command';
      return desk.sendResult;
    },
  };

  window.__TAURI__ = {
    core: {
      invoke(cmd, args = {}) {
        desk.calls.push([cmd, copy(args)]);
        return new Promise((resolve, reject) => setTimeout(() => {
          if (!Object.hasOwn(desk.commands, cmd)) { reject(`Command ${cmd} not found`); return; }
          if (hasHalf(args)) { reject(`invalid args for command ${cmd}: unexpected end of hex escape`); return; }
          try { Promise.resolve(desk.commands[cmd](copy(args))).then(v => resolve(copy(v)), reject); } catch (e) { reject(e); }
        }, desk.slow[cmd] || desk.delay));
      },
    },
    event: {
      listen(name, fn) {
        listeners.set(name, [...(listeners.get(name) || []), fn]);
        return Promise.resolve(() => {});
      },
    },
  };
})();
