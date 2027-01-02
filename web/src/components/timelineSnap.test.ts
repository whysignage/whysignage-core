import { describe, expect, it } from 'vitest';
import { snapResize } from './timelineSnap';

describe('snapResize', () => {
  describe('precise 12.345s and on/off toggling', () => {
    it('preserves exact integer milliseconds for 12.345s (12345ms) when snapping is disabled', () => {
      expect(snapResize(12345, 10, false, null)).toEqual({ ms: 12345, target: false });
      expect(snapResize(12345, 10, false, 12345)).toEqual({ ms: 12345, target: false });
      expect(snapResize(12345.4, 10, false, 12345)).toEqual({ ms: 12345, target: false });
      expect(snapResize(12345.6, 10, false, 12345)).toEqual({ ms: 12346, target: false });
    });

    it('snaps 12.345s (12345ms) to nearest second when enabled without a loop-fit target', () => {
      expect(snapResize(12345, 10, true, null)).toEqual({ ms: 12000, target: false });
      expect(snapResize(12500, 10, true, null)).toEqual({ ms: 13000, target: false });
      expect(snapResize(12499, 10, true, null)).toEqual({ ms: 12000, target: false });
    });

    it('toggles between exact integer and magnet/second snapping via enabled flag', () => {
      expect(snapResize(12320, 10, false, 12345)).toEqual({ ms: 12320, target: false });
      expect(snapResize(12320, 10, true, 12345)).toEqual({ ms: 12345, target: true });
      expect(snapResize(12200, 10, false, 12345)).toEqual({ ms: 12200, target: false });
      expect(snapResize(12200, 10, true, 12345)).toEqual({ ms: 12000, target: false });
    });

    it('clamps literal 12.345ms up to minimum 500ms', () => {
      expect(snapResize(12.345, 10, false, null)).toEqual({ ms: 500, target: false });
      expect(snapResize(12.345, 10, true, null)).toEqual({ ms: 500, target: false });
    });
  });

  describe('min and max clamping (500..3600000)', () => {
    it('clamps values below minimum to 500ms', () => {
      expect(snapResize(-1000, 10, false, null)).toEqual({ ms: 500, target: false });
      expect(snapResize(0, 10, false, null)).toEqual({ ms: 500, target: false });
      expect(snapResize(499.4, 10, false, null)).toEqual({ ms: 500, target: false });
      expect(snapResize(500, 10, false, null)).toEqual({ ms: 500, target: false });

      expect(snapResize(-1000, 10, true, null)).toEqual({ ms: 500, target: false });
      expect(snapResize(0, 10, true, null)).toEqual({ ms: 500, target: false });
      expect(snapResize(499, 10, true, null)).toEqual({ ms: 500, target: false });
    });

    it('clamps values above maximum to 3600000ms', () => {
      expect(snapResize(3_600_000, 10, false, null)).toEqual({ ms: 3_600_000, target: false });
      expect(snapResize(3_600_001, 10, false, null)).toEqual({ ms: 3_600_000, target: false });
      expect(snapResize(5_000_000, 10, false, null)).toEqual({ ms: 3_600_000, target: false });

      expect(snapResize(3_600_000, 10, true, null)).toEqual({ ms: 3_600_000, target: false });
      expect(snapResize(3_600_600, 10, true, null)).toEqual({ ms: 3_600_000, target: false });
      expect(snapResize(5_000_000, 10, true, null)).toEqual({ ms: 3_600_000, target: false });
    });
  });

  describe('loop-fit magnet behavior', () => {
    it('snaps to valid loop-fit within 6 screen pixels', () => {
      // msPerPixel = 10 => threshold = 60ms
      expect(snapResize(12285, 10, true, 12345)).toEqual({ ms: 12345, target: true });
      expect(snapResize(12405, 10, true, 12345)).toEqual({ ms: 12345, target: true });
      expect(snapResize(12284, 10, true, 12345)).toEqual({ ms: 12000, target: false });
      expect(snapResize(12406, 10, true, 12345)).toEqual({ ms: 12000, target: false });

      // Very zoomed in: msPerPixel = 1 => threshold = 6ms
      expect(snapResize(12351, 1, true, 12345)).toEqual({ ms: 12345, target: true });
      expect(snapResize(12352, 1, true, 12345)).toEqual({ ms: 12000, target: false });
    });

    it('caps magnet threshold at 400ms in zoomed-out views to prevent jumps', () => {
      // msPerPixel = 200 => 6px = 1200ms, capped at 400ms
      expect(snapResize(11945, 200, true, 12345)).toEqual({ ms: 12345, target: true });
      expect(snapResize(12745, 200, true, 12345)).toEqual({ ms: 12345, target: true });
      expect(snapResize(11944, 200, true, 12345)).toEqual({ ms: 12000, target: false });
      expect(snapResize(12746, 200, true, 12345)).toEqual({ ms: 13000, target: false });

      // Extremely zoomed out: msPerPixel = 1000 => still capped at 400ms
      expect(snapResize(12745, 1000, true, 12345)).toEqual({ ms: 12345, target: true });
      expect(snapResize(12746, 1000, true, 12345)).toEqual({ ms: 13000, target: false });
    });

    it('marks target true when loop-fit coincides with a whole second inside magnet range', () => {
      expect(snapResize(12050, 10, true, 12000)).toEqual({ ms: 12000, target: true });
      expect(snapResize(12100, 10, true, 12000)).toEqual({ ms: 12000, target: false });
    });

    it('rounds fractional valid fitMs to an integer millisecond', () => {
      expect(snapResize(12340, 10, true, 12345.4)).toEqual({ ms: 12345, target: true });
      expect(snapResize(12340, 10, true, 12345.6)).toEqual({ ms: 12346, target: true });
    });

    it('ignores invalid or out-of-range fitMs values', () => {
      expect(snapResize(12345, 10, true, Number.NaN)).toEqual({ ms: 12000, target: false });
      expect(snapResize(12345, 10, true, Number.POSITIVE_INFINITY)).toEqual({ ms: 12000, target: false });
      expect(snapResize(12345, 10, true, Number.NEGATIVE_INFINITY)).toEqual({ ms: 12000, target: false });
      expect(snapResize(500, 10, true, 499)).toEqual({ ms: 1000, target: false });
      expect(snapResize(500, 10, true, 0)).toEqual({ ms: 1000, target: false });
      expect(snapResize(500, 10, true, -500)).toEqual({ ms: 1000, target: false });
      expect(snapResize(3_600_000, 10, true, 3_600_001)).toEqual({ ms: 3_600_000, target: false });
    });
  });

  describe('invalid raw inputs safety', () => {
    it('handles non-finite rawMs safely', () => {
      expect(snapResize(Number.NaN, 10, false, null)).toEqual({ ms: 500, target: false });
      expect(snapResize(Number.NaN, 10, true, 12345)).toEqual({ ms: 500, target: false });
      expect(snapResize(Number.POSITIVE_INFINITY, 10, false, null)).toEqual({ ms: 500, target: false });
      expect(snapResize(Number.NEGATIVE_INFINITY, 10, true, 12345)).toEqual({ ms: 500, target: false });
    });

    it('handles extreme finite rawMs without overflow', () => {
      expect(snapResize(Number.MAX_VALUE, 10, true, null)).toEqual({ ms: 3_600_000, target: false });
      expect(snapResize(-Number.MAX_VALUE, 10, true, null)).toEqual({ ms: 500, target: false });
      expect(snapResize(-0, 10, false, null)).toEqual({ ms: 500, target: false });
    });

    it('handles non-positive or non-finite msPerPixel safely', () => {
      expect(snapResize(12350, 0, true, 12345)).toEqual({ ms: 12000, target: false });
      expect(snapResize(12350, -25, true, 12345)).toEqual({ ms: 12000, target: false });
      expect(snapResize(12350, Number.NaN, true, 12345)).toEqual({ ms: 12000, target: false });
      expect(snapResize(12350, Number.POSITIVE_INFINITY, true, 12345)).toEqual({ ms: 12000, target: false });
      expect(snapResize(12350, Number.NEGATIVE_INFINITY, true, 12345)).toEqual({ ms: 12000, target: false });
    });
  });
});
