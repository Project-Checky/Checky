import type { Metadata } from "next";

import { Mascot } from "@/components/Mascot";
import { MascotCallout } from "@/components/MascotCallout";
import { PageStack } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/Panel";
import { surface, surfacePad } from "@/components/surface";
import { cardTitle, sectionTitle } from "@/components/type";
import { Badge } from "@/components/ui/badge";
import {
  BRIEFING_MOODS,
  DEFAULT_MASCOT_VARIANT,
  MASCOT_MOOD_MEANING,
  MASCOT_MOODS,
  MASCOT_VARIANT_IDEA,
  MASCOT_VARIANT_NAME,
  MASCOT_VARIANTS,
  PAGE_MOODS,
  type MascotMood,
  type MascotVariant,
} from "@/lib/mascot";

export const metadata: Metadata = { title: "Checky gallery" };

const GROUPS: { title: string; description: string; moods: readonly MascotMood[] }[] = [
  { title: "Briefing moods", description: "The backend picks one per briefing.", moods: BRIEFING_MOODS },
  { title: "Page states", description: "The frontend picks one from the state of the page.", moods: PAGE_MOODS },
];

/*
  The point of the gallery is to see Checky on a fixed light and a fixed dark ground whatever the
  page theme is, so the swatches do not follow the theme: plain white, and a box that carries the dark
  theme of its own. The colour scheme of the box also decides which outline the drawing takes.
*/
const GROUNDS = [
  { name: "light", className: "scheme-light bg-white" },
  { name: "dark", className: "dark scheme-dark bg-background" },
] as const;

function MoodCard({ variant, mood }: { variant: MascotVariant; mood: MascotMood }) {
  return (
    <figure className={`flex min-w-0 flex-col gap-3 ${surface} ${surfacePad}`}>
      <div className="grid grid-cols-2 gap-2">
        {GROUNDS.map((ground) => (
          <div key={ground.name} className={`${ground.className} flex items-center justify-center rounded-md py-4 ring-1 ring-border`}>
            <Mascot variant={variant} mood={mood} size={88} label={`Checky, ${mood}, on ${ground.name}`} />
          </div>
        ))}
      </div>
      <figcaption className="flex flex-col gap-0.5">
        <span className={`${cardTitle} capitalize`}>{mood}</span>
        <span className="text-[13px] text-muted-foreground">{MASCOT_MOOD_MEANING[mood]}</span>
      </figcaption>
    </figure>
  );
}

export default function MascotGallery() {
  return (
    <PageStack>
      <PageHeader
        title="Checky"
        description="The mascot in all eight moods, on a light and a dark ground."
        meta={
          <span>
            Drawings from <span className="font-mono">scripts/build-checky.mjs</span>
          </span>
        }
      />

      {MASCOT_VARIANTS.map((variant) => (
        <section key={variant} className="flex flex-col gap-4 lg:gap-5" aria-label={`Variant ${variant}`}>
          {MASCOT_VARIANTS.length > 1 || variant !== DEFAULT_MASCOT_VARIANT ? (
            <div className="flex items-center gap-2">
              <h2 className={sectionTitle}>
                Variant {variant.toUpperCase()}: {MASCOT_VARIANT_NAME[variant]}
              </h2>
              {variant === DEFAULT_MASCOT_VARIANT ? <Badge variant="neutral">default</Badge> : null}
            </div>
          ) : null}

          {GROUPS.map((group) => (
            <div key={group.title} className="flex flex-col gap-3">
              <div className="flex flex-wrap items-baseline gap-x-3">
                <h2 className={sectionTitle}>{group.title}</h2>
                <span className="text-[13px] text-muted-foreground">{group.description}</span>
              </div>
              <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,15rem),1fr))] gap-4">
                {group.moods.map((mood) => (
                  <MoodCard key={mood} variant={variant} mood={mood} />
                ))}
              </div>
            </div>
          ))}

          <Panel title="In use" description={`${MASCOT_VARIANT_NAME[variant]}: ${MASCOT_VARIANT_IDEA[variant]}`}>
            <div className="flex flex-wrap items-center gap-3">
              <span className="w-24 text-[13px] text-muted-foreground">32px, still</span>
              {MASCOT_MOODS.map((mood) => (
                <Mascot key={mood} variant={variant} mood={mood} size={32} still label={mood} />
              ))}
            </div>
            <div className="flex flex-wrap items-center gap-3">
              <span className="w-24 text-[13px] text-muted-foreground">20px, still</span>
              {MASCOT_MOODS.map((mood) => (
                <Mascot key={mood} variant={variant} mood={mood} size={20} still label={mood} />
              ))}
            </div>
            <MascotCallout
              variant={variant}
              mood="attentive"
              size={56}
              framed={false}
              text="Cycle between lecture and exam over 14 references."
              detail="In the app this sentence links to its note."
            />
          </Panel>
        </section>
      ))}
    </PageStack>
  );
}
