package handlers

import (
	"encoding/json"
	"net/http"
	"sync"

	dispatchpb "ehub/proto/dispatch"
	walletpb "ehub/proto/wallet"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// Home is the BFF aggregate: it fans out to the wallet (and, when coordinates
// are supplied, dispatch) over gRPC and returns a single combined payload.
// Partial failures are reported per section rather than failing the whole call.
func (g *Gateway) Home(c *gin.Context) {
	ctx := c.Request.Context()
	uid := userID(c)

	var (
		balance      *walletpb.GetBalanceResponse
		transactions *walletpb.ListTransactionsResponse
		drivers      *dispatchpb.NearbyDriversResponse
		balanceErr   error
		txErr        error
		driversErr   error
	)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		balance, balanceErr = g.clients.Wallet.GetBalance(ctx, &walletpb.GetBalanceRequest{UserId: uid})
	}()
	go func() {
		defer wg.Done()
		transactions, txErr = g.clients.Wallet.ListTransactions(ctx, &walletpb.ListTransactionsRequest{UserId: uid, Limit: 5})
	}()

	lat, lng := parseFloat(c.Query("lat")), parseFloat(c.Query("lng"))
	wantDrivers := lat != 0 && lng != 0
	if wantDrivers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			drivers, driversErr = g.clients.Dispatch.NearbyDrivers(ctx, &dispatchpb.NearbyDriversRequest{
				Lat: lat, Lng: lng, Limit: 5,
			})
		}()
	}
	wg.Wait()

	payload := gin.H{"user_id": uid}
	if balanceErr == nil {
		payload["wallet"] = protoRaw(balance)
	} else {
		payload["wallet_error"] = statusMessage(balanceErr)
	}
	if txErr == nil {
		payload["transactions"] = protoRaw(transactions)
	} else {
		payload["transactions_error"] = statusMessage(txErr)
	}
	if wantDrivers {
		if driversErr == nil {
			payload["nearby_drivers"] = protoRaw(drivers)
		} else {
			payload["nearby_drivers_error"] = statusMessage(driversErr)
		}
	}
	c.JSON(http.StatusOK, payload)
}

// protoRaw marshals a protobuf message for embedding in a mixed JSON response.
func protoRaw(msg proto.Message) json.RawMessage {
	raw, err := protoMarshaller.Marshal(msg)
	if err != nil {
		return json.RawMessage(`null`)
	}
	return json.RawMessage(raw)
}

func statusMessage(err error) string {
	if st, ok := status.FromError(err); ok {
		return st.Message()
	}
	return "service unavailable"
}
