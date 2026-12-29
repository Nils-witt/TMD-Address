import type { GeoObjectFilter, HouseNumberFilter, StreetFilter } from './types';

// Every query key in one place, so what is cached (and cleared on logout) is
// visible at a glance and two hooks can't collide on a key by accident.
export const queryKeys = {
  streets: (filter: StreetFilter) => ['streets', 'list', filter] as const,
  street: (streetId: string) => ['streets', streetId] as const,
  cities: ['cities'] as const,
  districts: (city: string) => ['districts', city] as const,
  houseNumbers: (streetId: string) => ['house-numbers', streetId] as const,
  allHouseNumbers: (filter: HouseNumberFilter) => ['house-numbers', 'list', filter] as const,
  geoObjects: (filter: GeoObjectFilter) => ['geo-objects', 'list', filter] as const,
  apiTokens: ['api-tokens'] as const,
  collectors: ['collectors', 'list'] as const,
  collectorRuns: (collectorId: string) => ['collectors', collectorId, 'runs'] as const,
  collectorRun: (runId: string) => ['collector-runs', runId] as const,

  // Prefixes covering many keys at once, for invalidating a whole family
  // after a mutation.
  under: {
    // A street change can add or remove a city or district, too.
    streets: [['streets'], ['cities'], ['districts']] as const,
    // Deleting a house number detaches its geo objects; deleting a street
    // (which callers follow with this family, too) deletes them.
    houseNumbers: [['house-numbers'], ['geo-objects']] as const,
    geoObjects: [['geo-objects']] as const,
    apiTokens: [['api-tokens']] as const,
    // An import or a deletion by source changes rows of every kind.
    transferred: [
      ['streets'],
      ['cities'],
      ['districts'],
      ['house-numbers'],
      ['geo-objects'],
    ] as const,
    // A run changes rows of every kind.
    collectors: [
      ['collectors'],
      ['collector-runs'],
      ['streets'],
      ['cities'],
      ['districts'],
      ['house-numbers'],
      ['geo-objects'],
    ] as const,
  },
};
