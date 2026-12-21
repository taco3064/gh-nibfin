// The intro film that the Home page shows. The film and its poster are
// published by the nibfin-intro-video project on its own GitHub Pages; this
// repository keeps no copy.

/** The film's page; the file URLs below follow it, so a move is one change. */
export const introVideoPage = 'https://taco3064.github.io/nibfin-intro-video/'

export const introVideoUrl = `${introVideoPage}intro.mp4`

export const introPosterUrl = `${introVideoPage}poster.png`

export const introVideoTitle = 'Nibfin intro video'

/** The repository that holds the film's source. */
const introVideoRepo = 'https://github.com/taco3064/nibfin-intro-video'

/** The line under the film: what it says, its link's label and where it goes. */
export const introVideoCredit = 'This film was built by Nibfin, Issue by Issue.'
export const introVideoCreditLabel = 'See how'
export const introVideoCreditUrl = `${introVideoRepo}#how-nibfin-built-this`

// A constant, because reading the length from the film would download part of
// it before the click. Update it when the published render's length changes.
export const introVideoLength = '1:15'
