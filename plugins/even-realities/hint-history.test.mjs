import test from 'node:test';
import assert from 'node:assert/strict';
import { HintHistory } from './hint-history.mjs';

test('HintHistory keeps at most 10 newest hints and deduplicates consecutive identical entries', () => {
  const history = new HintHistory({ maxItems: 10 });
  for (let i = 1; i <= 12; i++) {
    assert.equal(history.record({ title: `힌트 ${i}`, text: `내용 ${i}` }), true);
  }
  assert.equal(history.length, 10);
  assert.equal(history.openLatest().title, '힌트 12');
  assert.equal(history.openAt(9).title, '힌트 3');

  // Consecutive duplicate should not push a new item
  assert.equal(history.record({ title: '힌트 12', text: '내용 12' }), false);
  assert.equal(history.length, 10);
});

test('HintHistory steps older and newer with counter labels and closes past newest', () => {
  const history = new HintHistory({ maxItems: 10 });
  history.record({ title: '첫 번째', text: '내용 1' });
  history.record({ title: '두 번째', text: '내용 2' });
  history.record({ title: '세 번째', text: '내용 3' });

  const opened = history.stepOlder();
  assert.equal(opened.changed, true);
  assert.equal(opened.item.titleWithCounter, '[1/3] 세 번째');

  const older1 = history.stepOlder();
  assert.equal(older1.changed, true);
  assert.equal(older1.item.titleWithCounter, '[2/3] 두 번째');

  const older2 = history.stepOlder();
  assert.equal(older2.changed, true);
  assert.equal(older2.item.titleWithCounter, '[3/3] 첫 번째');

  // Clamped at oldest
  const clamped = history.stepOlder();
  assert.equal(clamped.changed, false);
  assert.equal(clamped.item.titleWithCounter, '[3/3] 첫 번째');

  const newer1 = history.stepNewer();
  assert.equal(newer1.changed, true);
  assert.equal(newer1.closed, false);
  assert.equal(newer1.item.titleWithCounter, '[2/3] 두 번째');

  const newer2 = history.stepNewer();
  assert.equal(newer2.changed, true);
  assert.equal(newer2.closed, false);
  assert.equal(newer2.item.titleWithCounter, '[1/3] 세 번째');

  // Stepping newer from newest closes history view
  const closed = history.stepNewer();
  assert.equal(closed.changed, true);
  assert.equal(closed.closed, true);
  assert.equal(history.active, false);
});

test('HintHistory resets active browse cursor when a new hint is recorded', () => {
  const history = new HintHistory({ maxItems: 10 });
  history.record({ title: 'A', text: '본문 A' });
  history.record({ title: 'B', text: '본문 B' });
  history.openAt(1);
  assert.equal(history.active, true);

  history.record({ title: 'C', text: '본문 C' });
  assert.equal(history.active, false);
  assert.equal(history.openLatest().title, 'C');
});
