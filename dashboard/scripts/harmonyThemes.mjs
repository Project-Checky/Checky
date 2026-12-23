// The themes of team.harmony, by the same rules as internal/thinkers/team/harmony_themes.go, so the sample
// export shows what the thinker would write. The dashboard never runs this: it reads the themes from the note.
// internal/thinkers/team/testdata/harmony_themes_cases.json holds the cases both implementations must answer
// alike, and both its Go test and harmony.test.mjs run them, so a change to a rule goes into both files.

export const THEMES = [
  ["spread", "Review spread", ["reviewers_per_pr", "share_people_reviewing", "effective_reviewers"]],
  ["depth", "Review depth", ["comments_per_100_lines", "threads_per_pr", "share_thin", "share_without_approval", "share_self_merged", "share_changes_requested"]],
  ["flow", "Flow", ["median_minutes_to_merge"]],
  ["tone", "Tone", ["share_warm", "share_tense", "share_thanks", "share_positive_signs"]],
];
const DISCUSSION = ["comments_per_100_lines", "threads_per_pr"];
const BYPASS = ["share_thin", "share_without_approval", "share_self_merged"];
const COMMENT = ["share_warm", "share_tense", "share_thanks"];
const KIND = ["share_warm", "share_thanks"];
const NOT_ENOUGH = "Not enough data";
const NOT_MEASURED = "Not measured";
const FIRST_READING = "First reading";
const UNREADABLE = [NOT_ENOUGH, NOT_MEASURED, FIRST_READING];
const SHALLOWER = "Getting shallower";
const DEEPER = "Getting deeper";
const QUESTIONS = {
  spread: "Is review work resting on fewer people than before?",
  depth: "Is review getting lighter than the team would choose, for example through more merges without an approval?",
  flow: "What holds pull requests up on their way to merge?",
  tone: "Has something made review discussions harder lately?",
};
const NOUNS = {
  reviewers_per_pr: "reviewers per pull request",
  share_people_reviewing: "the share of active people who review others",
  effective_reviewers: "the effective number of reviewers",
  share_changes_requested: "the share with a change request",
  threads_per_pr: "review threads per pull request",
  comments_per_100_lines: "inline comments per 100 changed lines",
  share_self_merged: "the share merged by their author",
  share_without_approval: "the share merged without an approval",
  share_thin: "the share thinly reviewed",
  median_minutes_to_merge: "the median time to merge",
  share_positive_signs: "the positive share of reactions and emoji",
  share_warm: "the share of comments read as warm",
  share_tense: "the share of comments read as tense",
  share_thanks: "the share of comments that thank or praise",
};
const USES = { depth: " (comments, threads, thin reviews, merges without an approval and merges by their author)" };
const UNITS = {
  median_minutes_to_merge: "minutes",
  reviewers_per_pr: "per pull request",
  threads_per_pr: "per pull request",
  effective_reviewers: "people",
  comments_per_100_lines: "per 100 lines",
};
const WORDS = ["no", "one", "two", "three", "four", "five", "six"];
const ND = "not_enough_data";

const unitOf = (id) => UNITS[id] ?? (id.startsWith("share_") ? "share" : "");

/** movement() of the thinker: relative band, absolute on a zero baseline, the edge inside. */
export function movement(latest, baseline, band) {
  if (latest === null || latest === undefined || baseline === null || baseline === undefined) return ND;
  const near = (value) => Number(value.toFixed(9)) <= band;
  if (baseline === 0) return near(Math.abs(latest)) ? "level" : latest > 0 ? "up" : "down";
  if (near(Math.abs(latest - baseline) / Math.abs(baseline))) return "level";
  return latest > baseline ? "up" : "down";
}

function minutes(value) {
  if (Number(value.toFixed(0)) < 60) return `${value.toFixed(0)} min`;
  if (Number((value / 60).toFixed(1)) < 48) return `${(value / 60).toFixed(1)} h`;
  return `${(value / 1440).toFixed(1)} d`;
}

export function formatPair(id, ...values) {
  const unit = unitOf(id);
  if (unit === "share") {
    const digits = values.some((value) => Math.abs(value) * 100 > 0 && Math.abs(value) * 100 < 1) ? 1 : 0;
    return values.map((value) => `${(value * 100).toFixed(digits)}%`);
  }
  if (unit === "minutes") return values.map(minutes);
  if (values.every((value) => Number.isInteger(value))) return values.map((value) => `${value}`);
  const digits = Math.max(...values.map(Math.abs)) < 10 ? 2 : 1;
  return values.map((value) => value.toFixed(digits));
}

const formatValue = (id, value) => formatPair(id, value)[0];
const word = (n) => WORDS[n] ?? `${n}`;
const count = (n, one, many) => `${word(n)} ${n === 1 ? one : many}`;
const join = (parts) => (parts.length <= 2 ? parts.join(", and ") : `${parts.slice(0, -1).join(", ")}, and ${parts.at(-1)}`);
const capital = (text) => text.charAt(0).toUpperCase() + text.slice(1);

export function readThemes(signals) {
  const byId = new Map(signals.map((entry) => [entry.id, entry]));
  const way = (id) => byId.get(id)?.movement ?? ND;
  const figure = (id) => [byId.get(id)?.baseline ?? null, byId.get(id)?.latest?.value ?? null];
  const signed = (ids) => ids.filter((id) => way(id) !== ND);
  const of = (ids, direction) => ids.filter((id) => way(id) === direction);
  const step = (id) => {
    const [before, now] = figure(id);
    const verb = { up: "rose", down: "fell", level: "held level" }[way(id)] ?? "has no comparison";
    if ((way(id) === "up" || way(id) === "down") && before !== null && now !== null) {
      const [start, end] = formatPair(id, before, now);
      return `${NOUNS[id]} ${verb} from ${start} to ${end}`;
    }
    if (way(id) === "level" && now !== null) return `${NOUNS[id]} held level at ${formatValue(id, now)}`;
    return `${NOUNS[id]} ${verb}`;
  };
  const also = (n, what) => `${count(n, "more signal", "more signals")} also ${n === 1 ? "points" : "point"} to ${what}`;
  const steps = (ids, what = "", limit = 2) => {
    const parts = ids.slice(0, limit).map(step);
    if (ids.length > limit) parts.push(also(ids.length - limit, what));
    return join(parts);
  };
  const rest = (ids, moved) => {
    const level = ids.filter((id) => !moved.includes(id) && way(id) === "level");
    const open = ids.filter((id) => !moved.includes(id) && way(id) === ND);
    const parts = level.length > 0 ? [`${count(level.length, "other signal", "other signals")} held level`] : [];
    if (open.length > 0) {
      const has = open.length === 1 ? "has" : "have";
      parts.push(level.length > 0 ? `${word(open.length)} ${has} no comparison yet` : `${count(open.length, "other signal", "other signals")} ${has} no comparison yet`);
    }
    return parts.join(" and ");
  };
  const held = (ids, what) => {
    const level = of(ids, "level").length;
    const open = ids.length - signed(ids).length;
    if (open === 0) return `Each of the ${word(ids.length)} ${what} held level with the quarters before`;
    return `${capital(word(level))} of the ${word(ids.length)} ${what} held level with the quarters before, and ${word(open)} ${open === 1 ? "has" : "have"} no comparison yet`;
  };
  const theme = (id, reading, flag, sentence, ask = true) => {
    const [, label, ids] = THEMES.find((entry) => entry[0] === id);
    const text = capital(sentence);
    return { id, label, reading, flag, sentence: text.endsWith(".") ? text : `${text}.`, question: flag === "look" && ask ? QUESTIONS[id] : "", signals: [...ids] };
  };
  const tooFew = (id, ids) => {
    const n = signed(ids).length;
    return theme(id, NOT_ENOUGH, "none", `${n === 0 ? "None" : `Only ${word(n)}`} of the ${word(ids.length)} signals the reading uses${USES[id] ?? ""} can be compared with earlier quarters, and it needs two`);
  };

  const spread = (() => {
    const ids = THEMES[0][2];
    if (signed(ids).length < 2) return tooFew("spread", ids);
    const up = of(ids, "up");
    const down = of(ids, "down");
    const left = rest(ids, [...up, ...down]);
    const tail = left ? `, while ${left}` : "";
    if (up.length >= 2 && down.length === 0) return theme("spread", "Broadening", "good", steps(up, "", 3) + tail);
    if (down.length >= 2 && up.length === 0) return theme("spread", "Narrowing", "look", steps(down, "", 3) + tail);
    if (up.length === 0 && down.length === 0) return theme("spread", "Steady", "none", held(ids, "signals the reading uses"));
    if (up.length > 0 && down.length > 0) return theme("spread", "Mixed", "none", `${steps(up, "", 3)}, while ${steps(down, "", 3)}${left ? `, and ${left}` : ""}`);
    return theme("spread", "Mixed", "none", steps(up.length > 0 ? up : down, "", 3) + tail);
  })();

  const depth = (() => {
    const ids = [...DISCUSSION, ...BYPASS];
    if (signed(ids).length < 2) return tooFew("depth", ids);
    const shallow = [...of(BYPASS, "up"), ...of(DISCUSSION, "down")];
    const deep = [...of(BYPASS, "down"), ...of(DISCUSSION, "up")];
    const bypass = (list) => list.some((id) => BYPASS.includes(id));
    if (shallow.length >= 2 && shallow.length > deep.length && bypass(shallow)) return theme("depth", SHALLOWER, "look", steps(shallow, "shallower review"));
    if (deep.length >= 2 && deep.length > shallow.length && bypass(deep)) return theme("depth", DEEPER, "good", steps(deep, "deeper review"));
    if (shallow.length === 0 && deep.length === 0) return theme("depth", "Steady", "none", held(ids, `signals the reading uses${USES.depth}`));
    if (shallow.length > 0 && deep.length > 0) {
      let text = `${step(shallow[0])}, while ${step(deep[0])}`;
      const more = shallow.length - 1;
      const fewer = deep.length - 1;
      if (more > 0 && fewer > 0) text += `, and ${also(more, "shallower review")} and ${word(fewer)} more to deeper review`;
      else if (more > 0 || fewer > 0) text += `, and ${more > 0 ? also(more, "shallower review") : also(fewer, "deeper review")}`;
      return theme("depth", "Mixed", "none", text);
    }
    const [side, what] = shallow.length > 0 ? [shallow, "shallower review"] : [deep, "deeper review"];
    const text = steps(side, what);
    if (bypass(side)) {
      const left = rest(ids, side);
      return theme("depth", "Mixed", "none", text + (left ? `, while ${left}` : ""));
    }
    if (signed(BYPASS).length > 0) return theme("depth", "Mixed", "none", `${text}, with no ${shallow.length > 0 ? "rise" : "fall"} in merges around review`);
    return theme("depth", "Mixed", "none", `${text}; merges around review have no comparison yet`);
  })();

  const flow = (() => {
    const id = "median_minutes_to_merge";
    const said = step(id);
    if (way(id) === ND) return theme("flow", NOT_ENOUGH, "none", byId.get(id)?.reason || "The median time to merge cannot be compared with earlier quarters");
    if (way(id) === "down") {
      if (depth.reading === SHALLOWER) return theme("flow", "Faster", "none", `${said}, together with shallower reviews`);
      return theme("flow", "Faster", depth.reading === "Steady" || depth.reading === DEEPER ? "good" : "none", said);
    }
    if (way(id) === "up") return depth.reading === DEEPER ? theme("flow", "Slower", "none", `${said}, with the time going into deeper reviews`) : theme("flow", "Slower", "look", said);
    return theme("flow", "Steady", "none", said);
  })();

  const tone = (() => {
    const tense = way("share_tense");
    if (signed(COMMENT).length === 0) {
      const latest = (id) => figure(id)[1];
      const parts = [];
      if (latest("share_warm") !== null) parts.push(`${formatValue("share_warm", latest("share_warm"))} of judged comments read as warm`);
      if (latest("share_tense") !== null) parts.push(`${formatValue("share_tense", latest("share_tense"))} ${parts.length > 0 ? "as tense" : "of judged comments read as tense"}`);
      if (parts.length === 0 && latest("share_thanks") !== null) parts.push(`${formatValue("share_thanks", latest("share_thanks"))} of judged comments thank or praise`);
      if (parts.length > 0) return theme("tone", FIRST_READING, "none", `${parts.join(" and ")}, and there is no earlier quarter to compare with`);
      const reason = [...COMMENT, "share_positive_signs"].map((id) => byId.get(id)?.reason).find(Boolean);
      let text = reason || "The tone of comments was not measured";
      if (!text.startsWith("The tone of comments was not measured")) text = `The tone of comments was not measured: ${text.charAt(0).toLowerCase()}${text.slice(1)}`;
      text = text.replace(/\.+$/, "");
      if (signed(["share_positive_signs"]).length > 0) text += `; ${step("share_positive_signs")}`;
      return theme("tone", NOT_MEASURED, "none", text);
    }
    const up = of(KIND, "up");
    const down = of(KIND, "down");
    const calmer = tense === "down" ? ["share_tense"] : [];
    if (tense === "up") {
      const others = [...up, ...down];
      return theme("tone", "More tense", "look", step("share_tense") + (others.length > 0 ? `, while ${steps(others)}` : ""));
    }
    if (up.length > 0 && down.length > 0) return theme("tone", "Mixed", "none", `${step(up[0])}, while ${step(down[0])}${calmer.length > 0 ? `, and ${step("share_tense")}` : ""}`);
    if (up.length > 0) return theme("tone", "Warmer", "good", steps([...up, ...calmer], "", 3));
    if (tense === "down" && down.length === 0) {
      const left = rest(COMMENT, ["share_tense"]);
      return theme("tone", "Calmer", "good", step("share_tense") + (left ? `, while ${left}` : ""));
    }
    if (down.length > 0) return theme("tone", "Cooler", "none", steps([...down, ...calmer], "", 3));
    let text = held(COMMENT, "comment signals");
    if (way("share_positive_signs") === "up" || way("share_positive_signs") === "down") text += `; ${step("share_positive_signs")}`;
    return theme("tone", "Steady", "none", text);
  })();

  return [spread, depth, flow, tone];
}

export function headline(themes) {
  const readable = themes.filter((entry) => !UNREADABLE.includes(entry.reading));
  const look = themes.filter((entry) => entry.flag === "look").length;
  const good = themes.filter((entry) => entry.flag === "good").length;
  if (readable.length === 0) return "Not enough data yet.";
  if (look === 0 && good === 0) return readable.every((entry) => entry.reading === "Steady") ? "Steady." : "Nothing stands out.";
  if (good === 0) return look === 1 ? "Steady, with one thing to look at." : `${capital(word(look))} things to look at.`;
  if (look === 0) return good === 1 ? "One thing is going well." : `${capital(word(good))} things are going well.`;
  return `${capital(word(good))} ${good === 1 ? "thing" : "things"} going well, ${word(look)} to look at.`;
}
