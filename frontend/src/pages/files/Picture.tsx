import { useState } from 'react';

import { thumbURL } from '@/api/queries/useFiles';
import type { FileEntry } from '@/generated/zod';

import { Art } from './art';

/** A small picture of a photo, or the drawing of its kind for everything else. */
export function Picture({
  server,
  entry: e,
  className = '',
}: {
  server: string;
  entry: FileEntry;
  className?: string;
}) {
  const [broken, setBroken] = useState(false);
  if (e.kind === 'photos' && !e.dir && !broken)
    return (
      <img
        className={`fm-art ${className}`}
        src={thumbURL(server, e.path, e.modTime)}
        alt=""
        loading="lazy"
        decoding="async"
        onError={() => setBroken(true)}
      />
    );
  return (
    <Art
      name={e.name}
      kind={e.kind}
      dir={e.dir}
      count={e.count}
      shut={e.dir && e.locked}
      className={className}
    />
  );
}
