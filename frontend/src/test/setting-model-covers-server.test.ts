import { describe, expect, it } from 'vitest';

import { AllSettingSchema } from '@/generated/zod';
import { AllSetting } from '@/models/setting';

describe('AllSetting carries every setting the server stores', () => {
  it('has a field for each key of the server struct, because a missing one is saved as 0', () => {
    const modelKeys = new Set(Object.keys(new AllSetting()));
    const missing = Object.keys(AllSettingSchema.shape).filter((key) => !modelKeys.has(key));
    expect(missing).toEqual([]);
  });

  it('sends the monthly traffic plan back as the server gave it', () => {
    const saved = { ...new AllSetting({ trafficCapGB: 500, trafficResetDay: 15 }) };
    expect(saved.trafficCapGB).toBe(500);
    expect(saved.trafficResetDay).toBe(15);
  });

  it('defaults the reset day to 1, the lowest value the server accepts', () => {
    expect(new AllSetting().trafficResetDay).toBe(1);
  });
});
