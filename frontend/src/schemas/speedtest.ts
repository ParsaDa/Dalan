import { z } from 'zod';

const SpeedtestServerSchema = z.object({
  id: z.string(),
  name: z.string(),
  sponsor: z.string(),
  country: z.string(),
  host: z.string(),
  distance: z.number(),
});

export const SpeedtestResultSchema = z.object({
  server: SpeedtestServerSchema,
  pingMs: z.number(),
  jitterMs: z.number(),
  downMbps: z.number(),
  upMbps: z.number(),
  downPingMs: z.number().default(0),
  upPingMs: z.number().default(0),
  bytes: z.number().default(0),
  at: z.number(),
});
export type SpeedtestResult = z.infer<typeof SpeedtestResultSchema>;

export const SpeedtestStatusSchema = z.object({
  running: z.boolean(),
  queued: z.boolean().default(false),
  phase: z.string(),
  progress: z.number(),
  mbps: z.number(),
  pingMs: z.number(),
  server: SpeedtestServerSchema.optional(),
  downMbps: z.number().optional(),
  bytes: z.number().default(0),
  result: SpeedtestResultSchema.nullable(),
  error: z.string(),
  errorCode: z.string().default(''),
});
export type SpeedtestStatus = z.infer<typeof SpeedtestStatusSchema>;

export const SpeedtestOverviewSchema = z.object({
  target: z.string(),
  running: z.boolean(),
  queued: z.boolean(),
  last: SpeedtestResultSchema.nullable(),
});
export type SpeedtestOverview = z.infer<typeof SpeedtestOverviewSchema>;
