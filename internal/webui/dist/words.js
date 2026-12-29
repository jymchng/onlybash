// What the newer parts of the page say, in one place.

import { count } from './text.js';

export const words = {
  changes: 'Changes',
  changesTitle: (title) => `Changes: ${title}`,
  back: 'Back to the conversation',
  reading: 'Reading the changes…',
  notRead: 'The changes could not be read',
  tryAgain: 'Try again',
  readAgain: 'Read again',
  none: 'No file has changed since this conversation began.',
  notKnown: (why) => `The changes are not known: ${why}.`,
  about: 'What changed in the project folder since this conversation began, also by you or another program.',
  sum: (files, added, removed) => `${count(files, 'file', 'files')} changed, ${count(added, 'line', 'lines')} added, ${count(removed, 'line', 'lines')} removed.`,
  counted: (added, removed) => `${count(added, 'line', 'lines')} added, ${removed.toLocaleString('en')} removed`,
  more: 'There are more files. See them on your computer with /diff.',
  secret: 'May hold secrets. Open it on your computer.',
  secretNote: 'Files are kept back by their names, their content when it is the same, and your Read rules. A secret in another file is shown.',
  was: (name) => `was ${name}`,
  noText: 'No text to show.',
  cut: 'It is longer than this. See all of it on your computer.',
  bytes: (n) => (n < 1024 ? count(n, 'byte', 'bytes') : n < 1024 * 1024 ? `${(n / 1024).toFixed(1)} KB` : `${(n / 1024 / 1024).toFixed(1)} MB`),
  addPictures: 'Add pictures',
  pictures: 'Pictures to send',
  removePicture: (n) => `Remove picture ${n}`,
  picturesMost: (n) => `At most ${n} pictures go with one message.`,
  pictureNot: 'This file is no picture that the browser can read. PNG, JPEG, GIF and WebP can be sent.',
  withPictures: (n) => `With ${count(n, 'picture', 'pictures')}`,
  afterTurn: 'It has pictures, so it goes when the turn is over.',
  diffOf: (name) => `Diff of ${name}`,
};
