import type { Metadata } from "next";
import localFont from "next/font/local";
import { Suspense, type ReactNode } from "react";

import { DemoBanner } from "@/components/DemoBanner";
import { Companion } from "@/components/checky/Companion";
import { ThemeProvider } from "@/components/ThemeProvider";
import { TooltipProvider } from "@/components/ui/tooltip";
import { listRepos } from "@/lib/board";
import { BASE_PATH } from "@/lib/demo";
import { currentViewer } from "@/lib/viewer";

import "./globals.css";

// The font files are part of the repository, so build and demo need no network.
// One variable file per family covers every weight in use. Licences: src/fonts/LICENSE-*.txt.
const instrumentSans = localFont({
  src: "../fonts/instrument-sans-latin-variable.woff2",
  weight: "400 700",
  style: "normal",
  variable: "--font-instrument",
  display: "swap",
  fallback: ["system-ui", "sans-serif"],
});

const geistMono = localFont({
  src: "../fonts/geist-mono-latin-variable.woff2",
  weight: "100 900",
  style: "normal",
  variable: "--font-geist-mono",
  display: "swap",
  fallback: ["ui-monospace", "monospace"],
});

export const metadata: Metadata = {
  title: { default: "checky", template: "%s · checky" },
  description: "Notes about a codebase, each one traceable to a line of code.",
  icons: { icon: `${BASE_PATH}/checky/logo-icon.svg` },
};

// Every page reads the exported JSON files when it is requested, so a new export shows up without a rebuild.
export const dynamic = "force-dynamic";

export default async function RootLayout({ children }: { children: ReactNode }) {
  // Checky's chips on the start page name the repositories. Without a valid login (the login page) he gets none.
  const repos = (await currentViewer()) ? await listRepos() : [];

  return (
    // next-themes sets the theme class on <html> before React hydrates, so the attributes differ on purpose.
    <html lang="en" className={`${instrumentSans.variable} ${geistMono.variable}`} suppressHydrationWarning>
      <body className="flex min-h-screen flex-col">
        <ThemeProvider attribute="class" defaultTheme="system" enableSystem disableTransitionOnChange>
          <TooltipProvider>
            <DemoBanner />
            {children}
            {/* One Checky for every page (docs/adr/0261). In a Suspense, because he reads the search params. */}
            <Suspense fallback={null}>
              <Companion repos={repos.map((repo) => ({ name: repo.name, displayName: repo.display_name }))} />
            </Suspense>
          </TooltipProvider>
        </ThemeProvider>
      </body>
    </html>
  );
}
