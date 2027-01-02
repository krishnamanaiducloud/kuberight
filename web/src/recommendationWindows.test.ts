import { recommendationWindows } from './recommendationWindows'

it('offers only windows that fit the server step and inclusive point bound', () => {
  const hours = (step: number, points = 11000) =>
    recommendationWindows({ recommendationStepSeconds: step, maxQueryPoints: points }).map((x) => x.value)
  expect(hours(15)).toEqual(['1h', '24h'])
  expect(hours(60)).toContain('168h')
  expect(hours(60)).not.toContain('336h')
  expect(hours(3600)).not.toContain('1h')
  expect(hours(60, 1440)).toEqual(['1h'])
  expect(hours(60, 1441)).toEqual(['1h', '24h'])
})
