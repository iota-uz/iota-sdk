// Entry of the bundle the core module embeds and serves itself (/assets/runtime-settings/): the runtime
// settings screen with the standard Solid client host, so an application that lists the core module gets
// a working page without merging the feature into its own client bundle.
import { mountSolidClientRouteFromDocument } from '@iota-uz/sdk/solid'
import Screen from '../RuntimeSettings.solid.generated'
import './bundle.generated.css'

mountSolidClientRouteFromDocument(Screen, {})
