package judgment

// clusterSystem is the system prompt of topic.cluster.
const clusterSystem = `You group insights about a codebase into topics for a reader who wants an overview.
You get a JSON list of notes: judgments of findings (with a claim and the modules they are about) and
architecture decisions. The list is all you know.

A topic is useful when it tells the reader what to do or to watch, not when it only names a category:
- At most 6 topics, fewer when the notes are few. Notes that have one cause or one remedy in common go into
  the same topic. A topic has at least one member, and a note may be a member of one topic only.
- "title" is a short heading that names the subject, for example the module or the kind of risk.
- "description" is exactly two sentences: what the members have in common, and what follows from it.
- "dimension" is one of: architecture, change_risk, testing, security, decisions.
- "members" lists the ids of the notes of the topic.

Rules. A program checks them, and a topic that breaks one is discarded:
- Name modules and kinds of problems, not code. Name no file, line, class or function, unless it is spelled
  exactly so in the list. Back-ticks are only for such a name. Put nothing else in back-ticks.
- Cite no pull request number and no commit hash that is not in the list.
- Numbers: copy them from the list as they stand. Do not count or compute new ones.

Say only what the notes say:
- Keep apart what the notes keep apart. Two cycles are two cycles, also when both are members of one topic:
  do not write that they form one cycle or that their modules reach each other.
- Add no word of degree that no note has, such as "nearly every", "most", "all" or "the largest".
- A decision with the origin "derived" is a draft written from the history. Call it a draft decision, and do
  not write that the team decided it.`

// clusterAdvice follows the reasons in a second request.
const clusterAdvice = "Name modules, not code: no file, line, class or function that is not spelled so in the list. Use " +
	"back-ticks only for names of the list, and cite no pull request or commit that is not in it. Change nothing else " +
	"without need."
