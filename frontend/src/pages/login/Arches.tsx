import type { CSSProperties } from 'react';

const COUNT = 7;
const DOOR_WIDTH = 430;
const DOOR_HEIGHT = 664;

// Each arch is placed by how far it reaches past the door, so the corridor holds a door of any height.
const ARCHES = Array.from({ length: COUNT }, (_, i) => {
  const near = i / (COUNT - 1);
  const width = 1500 * (1 - near) ** 1.35 + 470;
  const height = 1130 * (1 - near) ** 1.25 + 700;
  const below = (1 - near) ** 1.4 * 330;
  return {
    '--i': i,
    '--side': `${Math.round((DOOR_WIDTH - width) / 2)}px`,
    '--top': `${Math.round(DOOR_HEIGHT + below - height)}px`,
    '--below': `${Math.round(-below)}px`,
    '--lit': near ** 1.7,
    '--edge': 0.05 + 0.4 * near ** 2,
  } as CSSProperties;
});

export default function Arches() {
  return (
    <div className="arches" aria-hidden="true">
      {ARCHES.map((style, i) => (
        <i key={i} style={style} />
      ))}
    </div>
  );
}
