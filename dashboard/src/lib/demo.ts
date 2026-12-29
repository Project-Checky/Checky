// Both settings are fixed at build time and empty in a normal build. Only the demo on GitHub Pages uses them.

/** The path the dashboard is served under, for example "/Checky". Next adds it to its own links, but not to fetch calls and images. */
export const BASE_PATH = process.env.NEXT_PUBLIC_BASE_PATH ?? "";

/** Read only: nobody can ask, review or start a run, and GitHub is not asked for issues. */
export const DEMO = process.env.NEXT_PUBLIC_DEMO === "1";

/** A path of the address bar or of a link in the page as the router knows it, without the base path. */
export function withoutBase(path: string, base = BASE_PATH): string {
  if (base === "" || (path !== base && !/^[/?#]/.test(path.slice(base.length))) || !path.startsWith(base)) return path;
  const rest = path.slice(base.length);
  return rest.startsWith("/") ? rest : `/${rest}`;
}

/** The path of the current page, without the base path. */
export const currentPath = (): string => withoutBase(window.location.pathname);
