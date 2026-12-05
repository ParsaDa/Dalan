import { useTranslation } from 'react-i18next';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';

import { useTorMutations } from '@/api/queries/useTor';
import { useTunnelMutations, type TunnelEngine } from '@/api/queries/useTunnels';
import { Btn, Pill, Sk } from '@/components/dl/primitives';
import { HttpUtil } from '@/utils';

const CheckSchema = z.object({
  id: z.string(),
  status: z.enum(['ok', 'warn', 'bad']),
  detail: z.string().default(''),
  fix: z.string().optional(),
});
type Check = z.infer<typeof CheckSchema>;

const HEALTH_KEY = ['server', 'doctor'] as const;
const PANEL_ROUTE = { via: 'panel', value: '' } as const;

async function fetchChecks(): Promise<Check[]> {
  const msg = await HttpUtil.get('/panel/api/server/doctor', undefined, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to check the server');
  return z.array(CheckSchema).parse(msg.obj ?? []);
}

// Every check reads as a title and what it is for; engine checks share one pair named after the engine.
function checkText(t: ReturnType<typeof useTranslation>['t'], id: string) {
  if (id.startsWith('engine-')) {
    const name =
      { backpack: 'BackPack', rakhsh: 'Rakhsh', ctunnel: 'C-Tunnel', tor: 'Tor' }[id.slice(7)] ??
      id;
    return { title: t('health.engine.title', { engine: name }), hint: t('health.engine.hint') };
  }
  return { title: t(`health.checks.${id}.title`), hint: t(`health.checks.${id}.hint`) };
}

export default function HealthPage() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const checks = useQuery({ queryKey: HEALTH_KEY, queryFn: fetchChecks });
  const { installEngine, installingEngine } = useTunnelMutations();
  const tor = useTorMutations();
  const bad = (checks.data ?? []).filter((c) => c.status !== 'ok').length;

  async function fix(check: Check) {
    const engine = check.fix?.replace('install:', '') ?? '';
    if (engine === 'tor') await tor.installEngine(PANEL_ROUTE);
    else await installEngine({ engine: engine as TunnelEngine, route: PANEL_ROUTE });
    await qc.invalidateQueries({ queryKey: HEALTH_KEY });
  }

  return (
    <>
      <div className="pagehead">
        <div>
          <h2 className="h2" style={{ fontSize: 28 }}>
            {t('menu.health')}
          </h2>
          <p>{t('health.subtitle')}</p>
        </div>
        <div className="row wrap">
          <Btn icon="refresh" onClick={() => checks.refetch()} disabled={checks.isFetching}>
            {t('health.recheck')}
          </Btn>
        </div>
      </div>
      <section className="tile" aria-label={t('menu.health')}>
        {checks.isLoading ? (
          <Sk h={160} />
        ) : (
          <>
            <Pill status={bad === 0 ? 'ok' : 'warn'}>
              {bad === 0 ? t('health.allGood') : t('health.needAttention', { n: bad })}
            </Pill>
            <div className="list" style={{ marginTop: 12 }}>
              {(checks.data ?? []).map((c) => {
                const text = checkText(t, c.id);
                return (
                  <div className="li" key={c.id} data-check={c.id}>
                    <div className="f1">
                      <div style={{ fontWeight: 750 }}>{text.title}</div>
                      <div className="mut" style={{ fontSize: 12.5 }}>
                        {text.hint}
                      </div>
                      {c.status !== 'ok' && c.detail && (
                        <div className="mut num" style={{ fontSize: 12 }}>
                          {c.detail}
                        </div>
                      )}
                    </div>
                    {c.fix?.startsWith('install:') && (
                      <Btn
                        size="sm"
                        kind="pri"
                        icon="down"
                        disabled={installingEngine || tor.installing}
                        onClick={() => fix(c)}
                      >
                        {t('health.install')}
                      </Btn>
                    )}
                    <Pill status={c.status}>{t(`health.status.${c.status}`)}</Pill>
                  </div>
                );
              })}
            </div>
          </>
        )}
      </section>
    </>
  );
}
