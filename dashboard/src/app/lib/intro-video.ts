// The intro video that the Home page shows. It and its cover image are hosted
// on YouTube; this repository keeps no copy of either.

const introVideoId = 'waDIq6QJr5o'

/** The video's YouTube page. */
export const introVideoUrl = `https://youtu.be/${introVideoId}`

/** YouTube's cover image for the video (16:9). It is the only thing loaded before the click. */
export const introCoverUrl = `https://i.ytimg.com/vi/${introVideoId}/maxresdefault.jpg`

/** The privacy-enhanced player, created only on the click; autoplay starts it then. */
export const introEmbedUrl = `https://www.youtube-nocookie.com/embed/${introVideoId}?autoplay=1&playsinline=1`

export const introVideoTitle = 'Nibfin: an AI coding pipeline that turns GitHub Issues into merged, verified code'

/** The line under the video: what it says, its link's label and where it goes. */
export const introVideoCredit = 'This video was built by Nibfin, Issue by Issue.'
export const introVideoCreditLabel = 'nfex-intro'
export const introVideoCreditUrl = 'https://github.com/taco3064/nfex-intro'

// A constant, because reading the length from YouTube would contact YouTube
// before the click. Update it when the video's length changes.
export const introVideoLength = '1:16'
