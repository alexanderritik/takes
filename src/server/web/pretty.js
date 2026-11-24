// Turns the engine's one-line descriptions into the words the pages show.
// The engine says "clip market in point 0 -> 36"; a person reads "market now
// starts 1.5s into its video instead of 0s". Nothing is decided here, only
// worded. Times arrive in frames; setRate says how many frames a second is.
(() => {
  const UUID = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/gi;
  let fps = 1;
  const setRate = (rate) => {
    const [n, d] = String(rate || "1").split("/").map(Number);
    fps = n / (d || 1) || 1;
  };
  const secs = (frames) => +(+frames / fps).toFixed(2) + "s";

  // nice is a clip's name as shown. IDs an editor made up become "new clip".
  function nice(id) {
    if (new RegExp("^" + UUID.source + "$", "i").test(id)) return "new clip " + id.slice(0, 4);
    const at = id.indexOf("@");
    if (at > 0) return `${nice(id.slice(0, at))} from ${secs(id.slice(at + 1))}`;
    return id;
  }
  // names replaces made-up IDs inside a sentence.
  const names = (text) => text.replace(UUID, (id) => nice(id));
  // ranges writes frames "0-48, 192-240" as "0s to 2s, 8s to 10s".
  const ranges = (text) => text.replace(/\b(\d+)-(\d+)\b/g, (_, a, b) => `${secs(a)} to ${secs(b)}`);
  const file = (name) => name;

  const rules = [
    [/^clip (\S+) imported$/, (m) => `${nice(m[1])} came with the import`],
    [/^clip (\S+) removed$/, (m) => `${nice(m[1])} removed`],
    [/^clip (\S+) added (.+?) \((.+), frames (\d+)-(\d+)\)$/,
      (m) => `${nice(m[1])} added ${names(m[2])}: ${m[3]} from ${secs(m[4])} to ${secs(m[5])}`],
    [/^clip (\S+) in point (\d+) -> (\d+)$/, (m) => `${nice(m[1])} now starts ${secs(m[3])} into its video instead of ${secs(m[2])}`],
    [/^clip (\S+) out point (\d+) -> (\d+)$/, (m) => `${nice(m[1])} now ends ${secs(m[3])} into its video instead of ${secs(m[2])}`],
    [/^clip (\S+) space before it (\d+) -> (\d+) frames$/, (m) => `${nice(m[1])} now has ${secs(m[3])} of nothing before it instead of ${secs(m[2])}`],
    [/^clip (\S+) moved, now plays (.+)$/, (m) => `${nice(m[1])} moved, now plays ${names(m[2])}`],
    [/^clip (\S+) video replaced: (.+) -> (.+)$/, (m) => `${nice(m[1])} now uses ${file(m[3])} instead of ${file(m[2])}`],
    [/^clip (\S+) moved to the (\S+) track$/, (m) => `${nice(m[1])} moved to the ${m[2]} track`],
    [/^clip (\S+) layer (\S+) -> (\S+)$/, (m) => `${nice(m[1])} now sits on layer ${m[3]} instead of ${m[2]}`],
    [/^clip (\S+) volume (\S+) -> (\S+)$/, (m) => `${nice(m[1])} volume ${m[2]} → ${m[3]}`],
    [/^clip (\S+) (muted|unmuted)$/, (m) => `${nice(m[1])} ${m[2]}`],
    [/^clip (\S+) cut into (\d+) parts \((.+)\), (.+)$/,
      (m) => `${nice(m[1])} cut into ${m[2]} parts (${names(m[3])}), ${ranges(m[4])}`],
    [/^clip (\S+): (.+)$/, (m) => `${nice(m[1])}: ${ranges(names(m[2]))}`], // a conflict
  ];

  // pretty words one change or conflict line.
  function pretty(line) {
    for (const [re, word] of rules) {
      const m = re.exec(line);
      if (m) return word(m);
    }
    return names(line);
  }

  // message words a version's title: what the history list shows.
  function message(text) {
    let m;
    if ((m = /^approve (\S+): (.*)$/.exec(text))) return { text: m[2], note: "approved, from " + m[1] };
    if ((m = /^import (.*)$/.exec(text))) return { text: "Imported " + m[1] };
    if ((m = /^merge (\S+) into (\S+)$/.exec(text))) return { text: `Combined ${m[1]} into ${m[2]}` };
    return { text };
  }

  window.takesPretty = { nice, names, pretty, message, secs, setRate };
})();
