// The e2e scenarios part: the same check as flagged.scenario.mjs, allowed: the run passes although the server trips
// it.
import flagged from './flagged.scenario.mjs';

export default { ...flagged, description: 'the flagged check, allowed', allow: ['e2e-flag'] };
