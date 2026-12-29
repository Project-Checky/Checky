import { EmptyState } from "@/components/EmptyState";
import { PenLine } from "@/components/Mark";
import { Mascot } from "@/components/Mascot";
import { PageStack } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { shellContainer, shellMain } from "@/components/shell";
import { getManifest, listRepos, resultsDir } from "@/lib/board";
import { navKinds } from "@/lib/plugins";
import { parsePersona } from "@/lib/persona";
import { cn } from "@/lib/utils";

import { HeroSearch, type HeroRepo } from "./HeroSearch";
import { HowItWorks } from "./HowItWorks";
import { viewFacts } from "./viewFacts";
import { ViewTiles } from "./ViewTiles";

export default async function HomePage(props: PageProps<"/">) {
  const [repos, search] = await Promise.all([listRepos(), props.searchParams]);
  const persona = parsePersona(search.persona);

  if (repos.length === 0) {
    return (
      <main className={shellMain}>
        <PageStack>
          <PageHeader title="Your repositories" />
          <EmptyState title="No export found" command="checky run">
            <p>
              The dashboard reads <code>index.json</code> from <code>{resultsDir()}</code> and found no repository there. Run the
              analysis, or set <code>CHECKY_RESULTS_DIR</code> to the folder with the export.
            </p>
          </EmptyState>
        </PageStack>
      </main>
    );
  }

  const manifests = await Promise.all(repos.map((repo) => getManifest(repo.name)));
  const heroRepos: HeroRepo[] = repos.map((repo, index) => ({
    name: repo.name,
    displayName: manifests[index]?.display_name ?? repo.display_name,
    slug: (manifests[index]?.github ?? repo.github ?? "").replace(/^https?:\/\/(www\.)?github\.com\//, ""),
  }));
  // The hero select starts on the first repository, so the tiles below start with the first one that has data.
  const startIndex = manifests.findIndex((manifest) => manifest !== null);
  const start = startIndex === -1 ? null : heroRepos[startIndex];

  const facts = start ? await viewFacts(start.name) : {};

  return (
    <main className="min-w-0 pb-16">
      {/* The picker below hangs half over the lower edge of the band, and Checky stands on it. */}
      <section className="band text-brand-foreground">
        <div className={cn(shellContainer, "relative pt-9 pb-[150px] sm:pt-14 sm:pb-[104px]")}>
          <h1 className="text-[40px] leading-[1.06] font-semibold sm:text-[52px] lg:text-[58px]">
            Hi.
            <br />
            What are we
            <br />
            tackling <PenLine>first?</PenLine>
          </h1>
          <p className="mt-6 max-w-[34em] text-base leading-relaxed max-sm:pr-9 sm:text-lg">
            Checky reads a Git repository and ranks what needs attention.
            <br className="max-sm:hidden" /> Every statement it makes leads back to the lines of code behind it.
          </p>
          <div className="absolute right-3 bottom-[33px] leading-none sm:right-10 sm:bottom-[20px] lg:bottom-[17px] [&>span]:size-[140px]! sm:[&>span]:size-[200px]! lg:[&>span]:size-[230px]!">
            <Mascot mood="waving" size={230} label="Checky" perch />
          </div>
        </div>
      </section>

      <div className={cn(shellContainer, "relative -mt-[46px] sm:-mt-10")}>
        <HeroSearch repos={heroRepos} action="What do I fix first?" />
      </div>

      {start ? <ViewTiles repo={start.name} displayName={start.displayName} kinds={navKinds(manifests[startIndex])} persona={persona} facts={facts} /> : null}
      <HowItWorks />
    </main>
  );
}
