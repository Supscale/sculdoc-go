// Package sculdoc is the official Go client of the Sculdoc API: generate PDF documents from versioned templates, one
// at a time or in batches, check data against the contract of a template version, import PDF and Word documents as
// templates, send any PDF for signature with Sculdoc Sign ([Client.Sign]), and verify webhooks.
//
// Every call takes a [context.Context] and goes through the [net/http.Client] of the [Client]; the client has no
// dependency outside the standard library. The models of the API (package
// github.com/Supscale/sculdoc-go/model) are generated from its OpenAPI document; the main ones are aliased here.
//
//	client := sculdoc.New("https://sculdoc.com", os.Getenv("SCULDOC_API_KEY"))
//	pdf, err := client.Render(ctx, sculdoc.RenderRequest{
//		Template: "invoice",
//		Version:  sculdoc.Pinned(3),
//		Data:     map[string]any{"number": "INV-0042"},
//	})
//	if err != nil {
//		return err
//	}
//	defer pdf.Close()
//	_, err = pdf.Save("invoice.pdf")
//
// Errors of the API are [*APIError] values, typed by status with [errors.Is] (for example [ErrValidation] for a 422)
// and carrying the stable machine code of the API and the id of the request.
//
// Documentation: https://sculdoc.com/en/docs/integration
package sculdoc
