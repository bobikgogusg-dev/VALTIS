# Third-Party Notices & Open-Source Asset Licenses

VALTIS Desktop uses only verified open-source libraries and public-domain audio/visual assets with zero proprietary rips.

## UI Sound Effects (`frontend/src/assets/sounds/`)
- **Source:** [UI SFX (`romainsimon/uisfx`)](https://github.com/romainsimon/uisfx) by Yuki Capital
- **Audio License:** **Creative Commons CC0 1.0 Universal Public Domain Dedication** (`LICENSE-AUDIO`)
- **Included Packs:** `glass`, `soft`, `minimal`, `scifi` (`tech`), `studio` (`classic`)
- **Usage:** Bundled offline as lightweight `.mp3` one-shot UI cues (`connect`, `connected`, `disconnect`, `switch`, `error`, `subscription`, `announcement`, `degradation`). No copyright attribution is legally required under CC0 1.0, credited here for transparency.

## Scenic Background Wallpapers (`frontend/src/assets/wallpapers/`)
- **14 Original VALTIS 3D & Scenic Landscapes (`valtis-obsidian-peaks`, `nordic-aurora`, `iceland-basalt`, `glacier-cavern`, `dolomites-dusk`, `fuji-midnight`, `patagonia-storm`, `misty-taiga`, `crimson-horizon`, `abyssal-ocean`, `tokyo-rain`, `seoul-dusk`, `nordic-bridge`, `milky-way-ridge`):** Original dark-mode landscapes and cityscapes created specifically for VALTIS Desktop.
- **12 Original Surreal / Otherworldly 3D Studio Renders (`surreal-event-horizon`, `surreal-aether-monolith`, `surreal-solar-eclipse`, `surreal-bioluminescent-abyss`, `surreal-astral-portal`, `surreal-quantum-silk`, `surreal-shattered-moon`, `surreal-liquid-mercury-dunes`, `surreal-obsidian-geode`, `surreal-sky-islands`, `surreal-astral-cathedral`, `surreal-nebula-rift`):** Original photorealistic 3D renders authored specifically for VALTIS Desktop.
- **17 Authentic NASA Space & Earth Photographs (`orbital-horizon` `iss073e0780028`, `orbital-sunrise` `iss023e057948`, `patagonia-glacier-fjord` `ED04-0056-101`, `europe-night-orbit` `iss023e029061`, `andromeda-starfield` `GSFC_20171208_Archive_e000839`, `whirlpool-galaxy` `PIA04230`, `jwst-carina-cliffs` `carina_nebula`, `hubble-pillars-infrared` `GSFC_20171208_Archive_e000842`, `crimson-nebula-ridge` `PIA03096`, `mystic-mountain-pillars` `GSFC_20171208_Archive_e002074`, `sapphire-bubble-nebula` `GSFC_20171208_Archive_e000382`, `iss-emerald-aurora` `iss072e159172`, `iss-horizon-aurora` `iss042e033478`, `veil-nebula-filaments` `GSFC_20171208_Archive_e000607`, `cassini-saturn-rings` `PIA08282`, `deep-spiral-galaxy` `hubble-sees-galaxy-hiding-in-the-night-sky_26774948406_o`, `iss-golden-metropolis` `iss040e091208`):** **License:** U.S. Federal Public Domain (`PD-USGov-NASA`, via `images-api.nasa.gov` / Wikimedia Commons). Cropped to 16:9 and color-graded for dark-mode readability.
- **15 Infinite-Resolution 8K 2D Minimalist Canvases (`proc-*` in `frontend/src/utils/proceduralWallpapers.ts`):** Original deterministic HTML5 Canvas 2D geometric art authored specifically for VALTIS Desktop (0 KB bundled raster weight, selectable separately in the 2D tab).

## Core Networking & Runtime Dependencies
- `sing-box` (GPL-3.0)
- `Xray-core` (MPL-2.0)
- `Wails v3` (MIT)
- `React`, `Zustand`, `Tailwind CSS`, `Lucide Icons` (MIT / ISC)
