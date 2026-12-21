package gobale

// BusinessChain exposes the business API: higher quotas, private chats, file_id media only
type BusinessChain struct{ b *Bot }

// Business opens the business API chain (charge the account from the Bale business panel first)
func (b *Bot) Business() *BusinessChain { return &BusinessChain{b: b} }

// Send opens a send chain routed through the business API
func (bc *BusinessChain) Send(chat any) *SendChain { return bc.b.Send(chat).Business() }

// Me calls the business getMe
func (bc *BusinessChain) Me() *Call[*User] { return bc.b.Me().Business() }
