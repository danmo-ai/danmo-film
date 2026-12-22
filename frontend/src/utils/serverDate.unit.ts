import { serverDate } from './serverDate';

function assert(condition: unknown, message: string) {
  if (!condition) throw new Error(message);
}

assert(serverDate('1797919545').toISOString() === '2026-12-22T06:05:45.000Z', 'epoch seconds');
assert(serverDate('2026-12-22T06:05:45.000Z').getTime() === 1797919545000, 'rfc 3339');
assert(Number.isNaN(serverDate('').getTime()), 'empty is invalid');
assert(Number.isNaN(serverDate(undefined).getTime()), 'missing is invalid');

console.log('serverDate.unit: ok');
