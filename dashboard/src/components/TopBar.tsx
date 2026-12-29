import { LogOutIcon } from "lucide-react";

import { authEnabled } from "@/lib/auth";
import { getManifest, listRepos } from "@/lib/board";
import { navFor } from "@/lib/nav";
import { navKinds } from "@/lib/plugins";
import { cn } from "@/lib/utils";
import { currentViewer } from "@/lib/viewer";

import { AppLink } from "./AppLink";
import { Logo } from "./Logo";
import { MainNav } from "./MainNav";
import { PersonaSwitch } from "./PersonaSwitch";
import { RepoSwitcher } from "./RepoSwitcher";
import { headerFocus, headerGhost, headerItem, headerItemLabel, shellContainer } from "./shell";
import { ThemeToggle } from "./ThemeToggle";

/**
 * The header. Row one: logo, Checky's seat, and the repository, the role and the theme. Row two, only
 * inside a repository: its views. There is no line between the rows, only a hairline under the header.
 * On the start page the bar takes the tint of the band below it, so the two are one surface.
 * With login on, the items end with the logout button.
 */
export async function TopBar({ repo }: { repo?: string }) {
  const [repos, manifest, viewer] = await Promise.all([listRepos(), repo ? getManifest(repo) : Promise.resolve(null), currentViewer()]);
  const role = authEnabled() ? viewer?.role : undefined;
  const links = repo ? navFor(repo, navKinds(manifest)) : [];

  return (
    <header className={cn("text-foreground", repo ? "border-b border-border bg-background" : "bg-background has-[+_main_.band]:bg-brand")}>
      <div className={cn(shellContainer, "flex h-16 items-center gap-1 min-[420px]:gap-2 sm:h-[76px] sm:gap-4")}>
        <AppLink href="/" title="All repositories" className={cn("-ml-1 shrink-0 rounded-md p-1 text-foreground", headerFocus)}>
          <Logo title="Checky, all repositories" className="h-7 sm:h-[35px]" />
        </AppLink>
        {/* Checky's seat on a page without a place of its own: the companion draws him here, next to the logo
            (components/checky, docs/adr/0303). There is no Ask field: to ask, one clicks Checky (docs/adr/0291). */}
        <span data-checky-home="" aria-hidden="true" />

        <div className="min-w-0 flex-1" />

        <div className="-mr-2.5 flex shrink-0 items-center gap-0.5">
          {repo ? <RepoSwitcher repos={repos} current={repo} /> : null}
          <PersonaSwitch />
          <ThemeToggle label="Theme" labelClassName={headerItemLabel} className={cn(headerItem, headerGhost, headerFocus)} />
          {role ? (
            <form method="post" action="/logout" className="contents">
              <button type="submit" title={`Logged in as ${role}`} className={cn(headerItem, headerGhost, headerFocus)}>
                <LogOutIcon aria-hidden="true" />
                <span className={headerItemLabel}>Log out</span>
              </button>
            </form>
          ) : null}
        </div>
      </div>

      {repo ? (
        <div className={cn(shellContainer, "flex items-center gap-4 pb-1.5")}>
          {/*
            Only the views scroll sideways, inside their own box, so a narrow
            screen never widens the page. The scrollbar is hidden because the row
            is short and the cut-off link makes the overflow obvious. The padding
            keeps the focus outline of the links inside the clipping box.
          */}
          <div className="-mx-3 min-w-0 flex-1 overflow-x-auto px-1 py-1 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
            <MainNav root={`/${repo}`} links={links} />
          </div>
        </div>
      ) : null}
    </header>
  );
}
